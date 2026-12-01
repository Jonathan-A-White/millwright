package postern

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/domain"
)

// posternBlobHash matches a sha256 hash, hex: 64 hex characters, postern's
// docs/protocol.md section 8.
var posternBlobHash = regexp.MustCompile(`^[0-9a-fA-F]{64}$`)

var _ application.Postern = (*HTTP)(nil)
var _ application.PosternStream = (*HTTP)(nil)
var _ application.Prompts = (*HTTP)(nil)
var _ application.IdeasOnlyReader = (*HTTP)(nil)
var _ application.PersonRegister = (*HTTP)(nil)

// httpTimeout bounds each call to the backend: it sits at the far end of a
// WireGuard tunnel, and a broadcast waits on WhatsOnChain behind it.
const httpTimeout = 60 * time.Second

// posternAuthScheme is the Authorization header's scheme token, postern's
// docs/api.md Authentication section: "Postern2 <pubkeyHex>:<nonceHex>:<sigHex>",
// the signature over the whole request (the v2 message), not the nonce alone.
const posternAuthScheme = "Postern2 "

// posternNonceReason is the reason code of the backend's 401 for a nonce it
// does not accept (unknown, expired, used, issued by another host or before
// it started). Nothing has been acted on when it is refused.
const posternNonceReason = "nonce"

// posternNoLicenceError is the postern backend's own error text (its
// server/internal/api/handlers.go, requireLicence) when the signed, verified
// key it was asked to prove holds no licence.
const posternNoLicenceError = "no licence held"

// ChallengeSigner proves control of a key to the postern backend, postern's
// docs/api.md Authentication section: its own compressed public key, and a
// signature over a request's v2 message, which carries a challenge nonce the
// backend issued. KeyFile is the real implementation.
type ChallengeSigner interface {
	// PublicKey reports the caller's compressed public key, hex.
	PublicKey() (pubKeyHex string, address string, err error)
	// SignMessage signs message, reporting a DER-encoded ECDSA signature, hex.
	SignMessage(message []byte) (sigHex string, err error)
}

// HTTP is the postern backend's HTTP API (postern's docs/api.md), at base —
// config postern_backend, the desktop's backend over WireGuard. Every
// endpoint but GET /api/challenge and /healthz requires proof that the
// caller holds a licensed key, so every call here first asks the backend for
// a fresh challenge nonce and signs the request, nonce included, with keys.
type HTTP struct {
	base   string
	client *http.Client
	// stream is the client the event stream is read with: no Timeout, which
	// would cut a stream that is meant to stay open; its ctx ends it.
	stream *http.Client
	keys   ChallengeSigner
}

// NewHTTP is the postern backend at base, e.g. http://desktop.mw:8787,
// authenticating every call with keys — the Mayor's postern key.
func NewHTTP(base string, keys ChallengeSigner) *HTTP {
	return &HTTP{base: strings.TrimRight(base, "/"), client: &http.Client{Timeout: httpTimeout}, stream: &http.Client{}, keys: keys}
}

// apiRecord is one record as GET /api/messages returns it. Its payload is
// read from scriptHex, the bytes on chain, not from the backend's own parse.
type apiRecord struct {
	Seq       int64  `json:"seq"`
	Txid      string `json:"txid"`
	ScriptHex string `json:"scriptHex"`
	// Signer is the key that signed the carrying transaction's first input,
	// or — for a record delivered directly (postern's docs/protocol.md
	// section 9) — the key that authenticated its delivery. Absent when the
	// backend cannot say.
	Signer string `json:"signer"`
	// SignerApps are the apps the signer's licences open, stamped on a
	// direct record as it arrived (postern's docs/protocol.md section 18).
	SignerApps []string `json:"signer_apps"`
}

// messagesPageLimit is how many records Messages asks the backend for in a
// page: GET /api/messages?since=&limit=.
const messagesPageLimit = 200

// Messages implements application.Postern: GET /api/messages?since=&limit=,
// drained page by page — each page asked from the previous page's next, until
// the backend says more is false — so a caller keeps one call and its
// signature. A page filtered to no records still moves the cursor on, to its
// next. A backend that answers with no more (an old one) is one page. A read
// that fails after some pages does not lose them: the error is an
// application.PosternReadCut holding the records read and the cursor after
// them, so the caller carries on from there rather than from since. A record
// that is not a postern message (another kind, or not a version-1 record at
// all) comes back with only its Seq and Txid, addressed to nobody, so the
// inbox's cursor still moves past it.
func (h *HTTP) Messages(ctx context.Context, since int64) ([]application.PosternRecord, error) {
	return h.messages(ctx, since, 0)
}

// MessagesBetween implements application.Postern: Messages from since, stopped
// at the first page that reaches until, and cut to the records at or before it.
func (h *HTTP) MessagesBetween(ctx context.Context, since, until int64) ([]application.PosternRecord, error) {
	if until <= since {
		return []application.PosternRecord{}, nil
	}
	return h.messages(ctx, since, until)
}

// messages is the paged read; until, when above zero, is the highest seq it
// returns, and no page is asked for once one has reached it.
func (h *HTTP) messages(ctx context.Context, since, until int64) ([]application.PosternRecord, error) {
	records := []application.PosternRecord{}
	from := since
	for {
		var body struct {
			Records []apiRecord `json:"records"`
			Next    int64       `json:"next"`
			More    bool        `json:"more"`
		}
		path := "/api/messages?since=" + strconv.FormatInt(since, 10) + "&limit=" + strconv.Itoa(messagesPageLimit)
		if err := h.authDo(ctx, http.MethodGet, path, nil, &body); err != nil {
			if since != from {
				return nil, &application.PosternReadCut{Records: records, Next: since, Err: err}
			}
			return nil, err
		}
		reached := false
		for _, r := range body.Records {
			if until > 0 && r.Seq > until {
				reached = true
				continue
			}
			if until > 0 && r.Seq == until {
				reached = true
			}
			record := application.PosternRecord{Seq: r.Seq, Txid: r.Txid, Signer: r.Signer, SignerApps: r.SignerApps}
			if raw, ok := DecodeRecordScript(r.ScriptHex); ok {
				var p application.PosternPayload
				if json.Unmarshal(raw, &p) == nil && p.Kind == application.PosternMessageKind {
					record.Class, record.From, record.To = p.Class, p.From, p.To
					record.Ts, record.Ciphertext = time.Unix(p.Ts, 0).UTC(), p.Ct
					record.Bead, record.Channel = p.Bead, p.Channel
				}
			}
			records = append(records, record)
		}
		// A backend that claims more but does not move its cursor would be
		// asked the same page for ever.
		if !body.More || body.Next <= since || reached || (until > 0 && body.Next >= until) {
			return records, nil
		}
		since = body.Next
	}
}

// RecordSeq implements application.Postern: GET /api/messages?txid=<txid>,
// which answers only the records of that transaction (or direct: name) and
// whose next is the index head. The record's seq when it is there, else the
// head. One request: nothing is paged.
func (h *HTTP) RecordSeq(ctx context.Context, txid string) (int64, error) {
	if txid == "" {
		// The backend reads ?txid= with no value as no filter and answers
		// every record of the index: the head is Head's to ask.
		return 0, fmt.Errorf("reading a record's place in the postern index needs a txid; the head is Head's")
	}
	var body struct {
		Records []apiRecord `json:"records"`
		Next    int64       `json:"next"`
	}
	if err := h.authDo(ctx, http.MethodGet, "/api/messages?txid="+url.QueryEscape(txid), nil, &body); err != nil {
		return 0, err
	}
	for _, r := range body.Records {
		if r.Txid == txid {
			return r.Seq, nil
		}
	}
	return body.Next, nil
}

// headProbeTxid is a name no record holds, asked of GET /api/messages?txid= so
// the backend answers no records and its next, the index head, in one bounded
// request. An empty txid= would be read as no filter: the whole index.
const headProbeTxid = "direct:head"

// Head implements application.Postern: the index head, read as the next of
// GET /api/messages?txid=direct:head, which answers no record.
func (h *HTTP) Head(ctx context.Context) (int64, error) {
	return h.RecordSeq(ctx, headProbeTxid)
}

// Utxos is one of bsv.Coins: GET /api/utxos/{address}.
func (h *HTTP) Utxos(ctx context.Context, address string) ([]application.PosternUtxo, error) {
	var body struct {
		Utxos []struct {
			Txid     string `json:"txid"`
			Vout     int    `json:"vout"`
			Satoshis int64  `json:"satoshis"`
			Height   int    `json:"height"`
		} `json:"utxos"`
	}
	if err := h.authDo(ctx, http.MethodGet, "/api/utxos/"+url.PathEscape(address), nil, &body); err != nil {
		return nil, err
	}
	utxos := make([]application.PosternUtxo, 0, len(body.Utxos))
	for _, u := range body.Utxos {
		utxos = append(utxos, application.PosternUtxo{Txid: u.Txid, Vout: u.Vout, Satoshis: u.Satoshis, Height: u.Height})
	}
	return utxos, nil
}

// Balance is one of bsv.Coins: GET /api/balance/{address},
// confirmed and unconfirmed together.
func (h *HTTP) Balance(ctx context.Context, address string) (int64, error) {
	var body struct {
		Confirmed   int64 `json:"confirmed"`
		Unconfirmed int64 `json:"unconfirmed"`
	}
	if err := h.authDo(ctx, http.MethodGet, "/api/balance/"+url.PathEscape(address), nil, &body); err != nil {
		return 0, err
	}
	return body.Confirmed + body.Unconfirmed, nil
}

// Broadcast is one of bsv.Coins: POST /api/broadcast.
func (h *HTTP) Broadcast(ctx context.Context, rawtx string) (string, error) {
	req, err := json.Marshal(struct {
		Rawtx string `json:"rawtx"`
	}{rawtx})
	if err != nil {
		return "", err
	}
	var body struct {
		Txid string `json:"txid"`
	}
	if err := h.authDo(ctx, http.MethodPost, "/api/broadcast", req, &body); err != nil {
		return "", err
	}
	if body.Txid == "" {
		return "", fmt.Errorf("the postern backend at %s took the broadcast but reported no txid", h.base)
	}
	return body.Txid, nil
}

// Deliver implements application.Postern: POST /api/messages
// {"scriptHex": <the record script carrying payload>}, postern's
// docs/protocol.md section 9, answered {"txid": "direct:…", "seq": n} — 201
// for a new record, 200 for bytes already delivered.
func (h *HTTP) Deliver(ctx context.Context, payload []byte) (string, error) {
	record, err := RecordScript(payload)
	if err != nil {
		return "", fmt.Errorf("building the record script: %w", err)
	}
	req, err := json.Marshal(struct {
		ScriptHex string `json:"scriptHex"`
	}{hex.EncodeToString(*record)})
	if err != nil {
		return "", err
	}
	var body struct {
		Txid string `json:"txid"`
		Seq  int64  `json:"seq"`
	}
	if err := h.authDo(ctx, http.MethodPost, "/api/messages", req, &body); err != nil {
		return "", err
	}
	if body.Txid == "" {
		return "", fmt.Errorf("the postern backend at %s took the message but reported no txid", h.base)
	}
	return body.Txid, nil
}

// promptWire is a prompt as the backend sends and takes it (postern's
// server/README.md, 'Saved prompts'): the signature is a list of option
// objects, and updatedAt and updatedBy are the backend's own stamps, which
// are read past and never sent.
type promptWire struct {
	Name      string       `json:"name"`
	Summary   string       `json:"summary"`
	Signature []optionWire `json:"signature"`
	Body      string       `json:"body"`
}

// optionWire is one option of a prompt's signature: the flag with its leading
// "--", its type (duration, string, int or bool), its default as a string,
// and whether it must be given.
type optionWire struct {
	Flag     string `json:"flag"`
	Type     string `json:"type"`
	Default  string `json:"default,omitempty"`
	Required bool   `json:"required,omitempty"`
	Help     string `json:"help,omitempty"`
}

// wirePrompt is p as the backend takes it. A spec that does not read is an
// error: the backend would refuse it anyway.
func wirePrompt(p domain.Prompt) (promptWire, error) {
	options, err := p.Options()
	if err != nil {
		return promptWire{}, err
	}
	wire := promptWire{Name: p.Name, Summary: p.Summary, Body: p.Body, Signature: make([]optionWire, len(options))}
	for i, o := range options {
		wire.Signature[i] = optionWire{Flag: "--" + o.Flag, Type: o.Type, Default: o.Default, Required: o.Required}
	}
	return wire, nil
}

// prompt is the wire prompt as the rest of mw holds it: each option as its
// spec. A required option keeps no default, as a spec cannot have both.
func (w promptWire) prompt() domain.Prompt {
	p := domain.Prompt{Name: w.Name, Summary: w.Summary, Body: w.Body, Signature: make([]string, len(w.Signature))}
	for i, o := range w.Signature {
		option := domain.PromptOption{Flag: strings.TrimPrefix(o.Flag, "--"), Type: o.Type, Default: o.Default, Required: o.Required}
		if option.Required {
			option.Default = ""
		}
		p.Signature[i] = option.String()
	}
	return p
}

// List implements application.Prompts: GET /api/prompts, answered a bare JSON
// array of prompts sorted by name ([] when none), authenticated as every call
// here is.
func (h *HTTP) List(ctx context.Context) ([]domain.Prompt, error) {
	var body []promptWire
	if err := h.authDo(ctx, http.MethodGet, "/api/prompts", nil, &body); err != nil {
		return nil, err
	}
	prompts := make([]domain.Prompt, len(body))
	for i, w := range body {
		prompts[i] = w.prompt()
	}
	return prompts, nil
}

// Get implements application.Prompts: GET /api/prompts/{name}, answered the
// prompt itself; a 404 is a prompt not saved, and not an error.
func (h *HTTP) Get(ctx context.Context, name string) (domain.Prompt, bool, error) {
	var wire promptWire
	err := h.authDo(ctx, http.MethodGet, "/api/prompts/"+url.PathEscape(name), nil, &wire)
	var status *statusError
	if errors.As(err, &status) && status.code == http.StatusNotFound {
		return domain.Prompt{}, false, nil
	}
	if err != nil {
		return domain.Prompt{}, false, err
	}
	return wire.prompt(), true, nil
}

// Put implements application.Prompts: PUT /api/prompts/{name} with
// {name, summary, signature, body}, saving the prompt whole in place of any
// of that name.
func (h *HTTP) Put(ctx context.Context, p domain.Prompt) error {
	wire, err := wirePrompt(p)
	if err != nil {
		return err
	}
	req, err := json.Marshal(wire)
	if err != nil {
		return err
	}
	_, err = h.authFetch(ctx, http.MethodPut, "/api/prompts/"+url.PathEscape(p.Name), req)
	return err
}

// Delete implements application.Prompts: DELETE /api/prompts/{name}; a 404 is
// a prompt already gone, and not an error.
func (h *HTTP) Delete(ctx context.Context, name string) error {
	_, err := h.authFetch(ctx, http.MethodDelete, "/api/prompts/"+url.PathEscape(name), nil)
	var status *statusError
	if errors.As(err, &status) && status.code == http.StatusNotFound {
		return nil
	}
	return err
}

// UploadBlob implements application.Postern: POST /api/blobs with the
// ciphertext as the body, postern's docs/protocol.md section 8, answered
// {"hash", "size"} — 201 for new bytes, 200 for bytes already stored. A hash
// that is not the body's own sha256 is refused: a message must never
// announce a blob other than the one sent.
func (h *HTTP) UploadBlob(ctx context.Context, blob []byte) (string, int64, error) {
	raw, err := h.authFetchAs(ctx, http.MethodPost, "/api/blobs", blob, "application/octet-stream")
	if err != nil {
		return "", 0, err
	}
	var body struct {
		Hash string `json:"hash"`
		Size int64  `json:"size"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		return "", 0, fmt.Errorf("the postern backend at %s answered POST /api/blobs with something that is not its JSON: %w", h.base, err)
	}
	sum := sha256.Sum256(blob)
	if want := hex.EncodeToString(sum[:]); !strings.EqualFold(body.Hash, want) {
		return "", 0, fmt.Errorf("the postern backend at %s stored the attachment under the hash %q, not its sha256 %s", h.base, body.Hash, want)
	}
	return strings.ToLower(body.Hash), body.Size, nil
}

// Me implements application.Postern: GET /api/me (postern's
// docs/protocol.md section 15), who the caller is and who the mill is. The
// mill is absent from the answer when the backend has none.
func (h *HTTP) Me(ctx context.Context) (application.PosternMe, error) {
	var body struct {
		Pubkey  string `json:"pubkey"`
		Mill    string `json:"mill"`
		Network string `json:"network"`
	}
	if err := h.authDo(ctx, http.MethodGet, "/api/me", nil, &body); err != nil {
		return application.PosternMe{}, err
	}
	return application.PosternMe{Pubkey: body.Pubkey, Mill: body.Mill, Network: body.Network}, nil
}

// IdeasOnly implements application.IdeasOnlyReader: GET /api/ideas-only/{pubkey},
// postern's docs/protocol.md section 25, whose state is the setting worked out
// by the backend's own clock. The Mayor's key reads any key's. A backend that
// answers 404 or 501 keeps none, and the key is off.
func (h *HTTP) IdeasOnly(ctx context.Context, pubkey string) (application.IdeasOnlyNow, error) {
	var body struct {
		Setting struct {
			Schedule *struct {
				Tz string `json:"tz"`
			} `json:"schedule"`
		} `json:"setting"`
		State struct {
			On    bool   `json:"on"`
			Until int64  `json:"until"`
			By    string `json:"by"`
		} `json:"state"`
	}
	if err := h.authDo(ctx, http.MethodGet, "/api/ideas-only/"+url.PathEscape(strings.ToLower(pubkey)), nil, &body); err != nil {
		// A backend with no such route (older than section 25) or no store for
		// it keeps no Ideas only: the key is not in the mode.
		var refused *statusError
		if errors.As(err, &refused) && (refused.code == http.StatusNotFound || refused.code == http.StatusNotImplemented) {
			return application.IdeasOnlyNow{}, nil
		}
		return application.IdeasOnlyNow{}, err
	}
	now := application.IdeasOnlyNow{On: body.State.On, Until: body.State.Until, By: body.State.By}
	if body.Setting.Schedule != nil {
		now.Tz = body.Setting.Schedule.Tz
	}
	return now, nil
}

// RegisterPerson implements application.PersonRegister: GET
// /api/register/person?key=<key>, the self-registered person a device key
// belongs to. The route is Postern2-signed (postern 0.8.22) and answers the
// mill's key, so the target is signed exactly as it is sent.
func (h *HTTP) RegisterPerson(ctx context.Context, key string) (application.Person, bool, error) {
	var body struct {
		Known      bool     `json:"known"`
		PersonID   string   `json:"personId"`
		Keys       []string `json:"keys"`
		DailyLimit int      `json:"dailyLimit"`
		// Billing is the person's billing mark, "max" or "api" (postern
		// mw-cvwm1u.22); a backend before it says nothing, which is the Max.
		Billing string `json:"billing"`
	}
	if err := h.authDo(ctx, http.MethodGet, "/api/register/person?key="+url.QueryEscape(key), nil, &body); err != nil {
		return application.Person{}, false, err
	}
	if !body.Known {
		return application.Person{}, false, nil
	}
	return application.Person{ID: body.PersonID, Keys: body.Keys, DailyLimit: body.DailyLimit, Billing: body.Billing}, true, nil
}

// authDo is do, proven to the backend first: it asks for a fresh challenge
// (postern's docs/api.md Authentication section — a nonce is consumed the
// moment it is presented, so every call needs its own), signs it with keys,
// and carries the result as the request's Authorization header. A key the
// backend answers holds no licence is reported plainly, naming the key,
// rather than the backend's own terse 401.
func (h *HTTP) authDo(ctx context.Context, method, path string, body []byte, into any) error {
	raw, err := h.authFetch(ctx, method, path, body)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(raw, into); err != nil {
		return fmt.Errorf("the postern backend at %s answered %s %s with something that is not its JSON: %w", h.base, method, path, err)
	}
	return nil
}

// authFetch is fetch, proven to the backend first exactly as authDo is, and
// reporting the raw body rather than unmarshaling it.
func (h *HTTP) authFetch(ctx context.Context, method, path string, body []byte) ([]byte, error) {
	return h.authFetchAs(ctx, method, path, body, "application/json")
}

// authFetchAs is authFetch with a body of contentType rather than JSON.
//
// A call is tried once more, from a fresh challenge (the first one was
// spent), in two cases, and never more than once in all. A 401 with reason
// "nonce" is refused before anything is acted on, whatever the method: the
// home restarted, or the standby issued the challenge. A GET that times out:
// a backend just restarted walks its licence chain on the first call,
// outlasting the timeout, and has the answer cached for the second. A POST
// or DELETE is never repeated on a timeout, and no call whose own ctx is
// done is repeated.
func (h *HTTP) authFetchAs(ctx context.Context, method, path string, body []byte, contentType string) ([]byte, error) {
	pubKeyHex, raw, err := h.authFetchOnce(ctx, method, path, body, contentType)
	if err != nil && ctx.Err() == nil && (isNonceRefusal(err) || method == http.MethodGet && isTimeout(err)) {
		pubKeyHex, raw, err = h.authFetchOnce(ctx, method, path, body, contentType)
	}
	if err != nil {
		if strings.Contains(err.Error(), posternNoLicenceError) {
			return nil, fmt.Errorf("the postern key %s holds no licence: mint one before mw can use the postern backend at %s", pubKeyHex, h.base)
		}
		return nil, err
	}
	return raw, nil
}

// isTimeout reports whether err, however wrapped, is a network timeout: the
// client's own Timeout running out.
func isTimeout(err error) bool {
	var netErr net.Error
	return errors.As(err, &netErr) && netErr.Timeout()
}

// isNonceRefusal reports whether err is the backend's 401 with reason "nonce".
func isNonceRefusal(err error) bool {
	var status *statusError
	return errors.As(err, &status) && status.code == http.StatusUnauthorized && status.reason == posternNonceReason
}

// authFetchOnce is one challenge, signature and call, reporting the caller's
// public key beside the raw body.
func (h *HTTP) authFetchOnce(ctx context.Context, method, path string, body []byte, contentType string) (pubKeyHex string, raw []byte, err error) {
	pubKeyHex, header, err := h.authHeader(ctx, method, path, body)
	if err != nil {
		return "", nil, err
	}
	raw, err = h.fetchAs(ctx, method, path, body, header, contentType)
	return pubKeyHex, raw, err
}

// Blob implements application.Postern: GET /api/blobs/{hash} (postern's
// docs/protocol.md section 8), the whole ciphertext body an attachment was
// uploaded as, untouched. A hash that is not 64 hex characters is refused
// before any network call.
func (h *HTTP) Blob(ctx context.Context, hash string) ([]byte, error) {
	if !posternBlobHash.MatchString(hash) {
		return nil, fmt.Errorf("%q is not a sha256 hash, 64 hex characters: refusing to ask the postern backend for it", hash)
	}
	return h.authFetch(ctx, http.MethodGet, "/api/blobs/"+url.PathEscape(hash), nil)
}

// DeleteBlob implements application.Postern: DELETE /api/blobs/{hash}
// (postern's docs/protocol.md section 18), answered 204. A 404 is a blob
// already gone, and not an error. A hash that is not 64 hex characters is
// refused before any network call.
func (h *HTTP) DeleteBlob(ctx context.Context, hash string) error {
	if !posternBlobHash.MatchString(hash) {
		return fmt.Errorf("%q is not a sha256 hash, 64 hex characters: refusing to ask the postern backend to delete it", hash)
	}
	_, err := h.authFetch(ctx, http.MethodDelete, "/api/blobs/"+url.PathEscape(hash), nil)
	var status *statusError
	if errors.As(err, &status) && status.code == http.StatusNotFound {
		return nil
	}
	return err
}

// statusError is the backend answering outside 2xx: its status, what it said,
// and the reason code of a refusal (docs/api.md), empty when it named none.
type statusError struct {
	code   int
	said   string
	reason string
}

func (e *statusError) Error() string { return e.said }

// PosternStatus implements application.PosternRefusal.
func (e *statusError) PosternStatus() int { return e.code }

// authHeader asks the backend for a fresh challenge nonce and signs the
// request about to be sent with keys, reporting the caller's own public key
// alongside the Authorization header value it built, postern's docs/api.md
// Authentication section: "Postern2 <pubkeyHex>:<nonceHex>:<sigHex>". The
// signature covers method, the request target exactly as it goes on the
// request line, the body's exact bytes (none hashes the empty string) and the
// nonce.
func (h *HTTP) authHeader(ctx context.Context, method, path string, body []byte) (pubKeyHex, header string, err error) {
	pubKeyHex, _, err = h.keys.PublicKey()
	if err != nil {
		return "", "", fmt.Errorf("reading the postern key to authenticate to the backend: %w", err)
	}
	target, err := h.requestTarget(path)
	if err != nil {
		return "", "", err
	}
	nonce, err := h.challenge(ctx)
	if err != nil {
		return "", "", err
	}
	sigHex, err := h.keys.SignMessage(signedMessage(method, target, body, nonce))
	if err != nil {
		return "", "", fmt.Errorf("signing the postern backend's challenge: %w", err)
	}
	return pubKeyHex, posternAuthScheme + pubKeyHex + ":" + nonce + ":" + sigHex, nil
}

// requestTarget is path as the HTTP client puts it on the request line:
// percent-encodings as written, the query included.
func (h *HTTP) requestTarget(path string) (string, error) {
	u, err := url.Parse(h.base + path)
	if err != nil {
		return "", fmt.Errorf("asking the postern backend at %s: %w", h.base, err)
	}
	return u.RequestURI(), nil
}

// signedMessage is the v2 message of postern's docs/api.md Authentication
// section: five parts joined by a single line feed, none at the end.
func signedMessage(method, target string, body []byte, nonce string) []byte {
	bodyHash := sha256.Sum256(body)
	return []byte(strings.Join([]string{"postern-v2", method, target, hex.EncodeToString(bodyHash[:]), nonce}, "\n"))
}

// challenge asks the backend for a nonce to sign: GET /api/challenge, the one
// endpoint besides /healthz that needs no proof of its own.
func (h *HTTP) challenge(ctx context.Context) (string, error) {
	var body struct {
		Nonce string `json:"nonce"`
	}
	if err := h.do(ctx, http.MethodGet, "/api/challenge", nil, &body, ""); err != nil {
		return "", fmt.Errorf("asking the postern backend for a challenge: %w", err)
	}
	if body.Nonce == "" {
		return "", fmt.Errorf("the postern backend at %s issued an empty challenge nonce", h.base)
	}
	return body.Nonce, nil
}

// do makes one call to the backend and reads its JSON answer into into,
// carrying authHeader as the request's Authorization header when it is not
// empty.
func (h *HTTP) do(ctx context.Context, method, path string, body []byte, into any, authHeader string) error {
	raw, err := h.fetch(ctx, method, path, body, authHeader)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(raw, into); err != nil {
		return fmt.Errorf("the postern backend at %s answered %s %s with something that is not its JSON: %w", h.base, method, path, err)
	}
	return nil
}

// fetch makes one call to the backend and reports its raw body, carrying
// authHeader as the request's Authorization header when it is not empty. An
// answer outside 2xx is an error carrying the status and the backend's own
// {"error": ...} message: 201 is how a POST that stored something new
// answers (postern's docs/protocol.md sections 8 and 9).
func (h *HTTP) fetch(ctx context.Context, method, path string, body []byte, authHeader string) ([]byte, error) {
	return h.fetchAs(ctx, method, path, body, authHeader, "application/json")
}

// unreachable is an error of reaching the backend at all, which is
// application.ErrPosternUnreachable and says its own words.
type unreachable struct{ error }

func (u unreachable) Unwrap() error { return u.error }

func (u unreachable) Is(target error) bool { return target == application.ErrPosternUnreachable }

// cutByTheNetwork reports whether err, from reading an answer's body, is the
// connection failing rather than anything in the answer: a reset, a broken pipe,
// a connection closed short of the length it promised, or a network timeout. A
// call whose own ctx is done was not cut by the backend (mw-6ww.171).
func cutByTheNetwork(ctx context.Context, err error) bool {
	if ctx.Err() != nil {
		return false
	}
	var netErr net.Error
	return errors.As(err, &netErr) ||
		errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.EPIPE) ||
		errors.Is(err, io.ErrUnexpectedEOF)
}

// failedDo is the error of a Do that failed: unreachable, as an outage is,
// unless the caller's own ctx is done, when the call was ended by its caller and
// the error is a plain one that still says context.Canceled or
// context.DeadlineExceeded (mw-6ww.173).
func failedDo(ctx context.Context, base string, err error) error {
	failed := fmt.Errorf("reaching the postern backend at %s: %w", base, err)
	if ctx.Err() != nil {
		return failed
	}
	return unreachable{failed}
}

// fetchAs is fetch with a body of contentType.
func (h *HTTP) fetchAs(ctx context.Context, method, path string, body []byte, authHeader, contentType string) ([]byte, error) {
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, h.base+path, reader)
	if err != nil {
		return nil, fmt.Errorf("asking the postern backend at %s: %w", h.base, err)
	}
	if body != nil {
		req.Header.Set("Content-Type", contentType)
	}
	if authHeader != "" {
		req.Header.Set("Authorization", authHeader)
	}
	resp, err := h.client.Do(req)
	if err != nil {
		return nil, failedDo(ctx, h.base, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		cut := fmt.Errorf("reading the postern backend's answer to %s %s: %w", method, path, err)
		if cutByTheNetwork(ctx, err) {
			return nil, unreachable{cut}
		}
		return nil, cut
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		var said struct {
			Error  string `json:"error"`
			Reason string `json:"reason"`
		}
		if json.Unmarshal(raw, &said) != nil || said.Error == "" {
			said.Error = strings.TrimSpace(string(raw))
		}
		return nil, &statusError{code: resp.StatusCode, reason: said.Reason, said: fmt.Sprintf("the postern backend at %s said %d to %s %s: %s", h.base, resp.StatusCode, method, path, said.Error)}
	}
	return raw, nil
}

// Events implements application.PosternStream: GET /api/events, postern's
// docs/protocol.md section 10, read as server-sent events. A hello's head and
// a message's seq both come back as the event's Seq; a comment (the ping) and
// an event it does not know are skipped.
func (h *HTTP) Events(ctx context.Context, onEvent func(application.PosternEvent) error) error {
	_, header, err := h.authHeader(ctx, http.MethodGet, "/api/events", nil)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, h.base+"/api/events", nil)
	if err != nil {
		return fmt.Errorf("asking the postern backend at %s for its event stream: %w", h.base, err)
	}
	req.Header.Set("Authorization", header)
	req.Header.Set("Accept", "text/event-stream")
	resp, err := h.stream.Do(req)
	if err != nil {
		return failedDo(ctx, h.base, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		said, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("the postern backend at %s said %d to GET /api/events: %s", h.base, resp.StatusCode, strings.TrimSpace(string(said)))
	}

	reader := bufio.NewReader(resp.Body)
	var kind, data string
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fmt.Errorf("the postern backend's event stream at %s ended: %w", h.base, err)
		}
		line = strings.TrimRight(line, "\r\n")
		switch {
		case line == "":
			event, ok := parseStreamEvent(kind, data)
			kind, data = "", ""
			if !ok {
				continue
			}
			if err := onEvent(event); err != nil {
				return err
			}
		case strings.HasPrefix(line, ":"):
		case strings.HasPrefix(line, "event:"):
			kind = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
		case strings.HasPrefix(line, "data:"):
			data += strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		}
	}
}

// parseStreamEvent reads one event of the stream: a hello, a message or an
// ideas-only, the three TalkWait looks at. ok is false for any other, or one whose data is not
// the JSON the docs show.
func parseStreamEvent(kind, data string) (event application.PosternEvent, ok bool) {
	var body struct {
		Head  int64  `json:"head"`
		Seq   int64  `json:"seq"`
		Key   string `json:"key"`
		On    bool   `json:"on"`
		Until int64  `json:"until"`
	}
	if json.Unmarshal([]byte(data), &body) != nil {
		return application.PosternEvent{}, false
	}
	switch kind {
	case application.PosternEventIdeasOnly:
		return application.PosternEvent{Kind: kind, Key: body.Key, On: body.On, Until: body.Until}, true
	case application.PosternEventHello:
		return application.PosternEvent{Kind: kind, Seq: body.Head}, true
	case application.PosternEventMessage:
		return application.PosternEvent{Kind: kind, Seq: body.Seq}, true
	}
	return application.PosternEvent{}, false
}
