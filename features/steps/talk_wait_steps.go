package steps

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/infrastructure/postern"

	"github.com/cucumber/godog"
)

// talkConn is one open /api/events connection of the fake backend.
type talkConn struct {
	out  chan string
	drop chan struct{}
}

// talkBackend is a postern backend that speaks just enough of docs/api.md for
// mw talk wait: GET /api/challenge, GET /api/events as server-sent events and
// GET /api/messages?since=&limit=, paged. It is the real wire, so the real HTTP adapter runs
// against it.
type talkBackend struct {
	mu        sync.Mutex
	records   []map[string]any
	conns     map[*talkConn]bool
	connected int
	// bareTxid, when set, is the txid the next record indexed goes by, as one
	// that came by chain does; empty gives "direct:<seq>".
	bareTxid string
	// ideas is the backend's Ideas only and the records the Mayor delivered
	// (talk_wait_ideas_steps.go).
	ideas talkIdeasBackend
	// blobs is GET /api/blobs/{hash}'s store, and blobFetches how many times
	// it was asked for one, served or not.
	blobs       map[string][]byte
	blobFetches int
	// queued is how many message and Ideas only events were queued for a
	// stream (talk_wait_limitheld.go counts the ones the wait has handled).
	queued atomic.Int64
}

func (b *talkBackend) handler(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/api/challenge":
		fmt.Fprint(w, `{"nonce":"a-nonce"}`)
	case "/api/messages":
		if r.Method == http.MethodPost {
			b.deliverRoute(w, r)
			return
		}
		since, _ := strconv.ParseInt(r.URL.Query().Get("since"), 10, 64)
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		b.mu.Lock()
		var found []map[string]any
		for _, record := range b.records {
			if record["seq"].(int64) > since {
				found = append(found, record)
			}
		}
		b.mu.Unlock()
		if limit <= 0 || len(found) <= limit {
			json.NewEncoder(w).Encode(map[string]any{"records": found})
			return
		}
		// A page: limit records, next the last of them, more still to come.
		page := found[:limit]
		json.NewEncoder(w).Encode(map[string]any{"records": page, "next": page[limit-1]["seq"], "more": true})
	case "/api/events":
		b.stream(w, r)
	default:
		if hash, ok := strings.CutPrefix(r.URL.Path, "/api/blobs/"); ok && r.Method == http.MethodGet {
			b.mu.Lock()
			b.blobFetches++
			body, found := b.blobs[hash]
			b.mu.Unlock()
			if !found {
				http.Error(w, "no such blob", http.StatusNotFound)
				return
			}
			w.Write(body)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/ideas-only/") {
			b.ideasRoute(w, r)
			return
		}
		http.NotFound(w, r)
	}
}

// stream is GET /api/events: it subscribes before it says hello, as the real
// backend does, so that nothing indexed in between is missed.
func (b *talkBackend) stream(w http.ResponseWriter, r *http.Request) {
	flusher := w.(http.Flusher)
	conn := &talkConn{out: make(chan string, 64), drop: make(chan struct{})}
	b.mu.Lock()
	b.conns[conn] = true
	b.connected++
	head := len(b.records)
	b.mu.Unlock()
	defer func() {
		b.mu.Lock()
		delete(b.conns, conn)
		b.mu.Unlock()
	}()

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	fmt.Fprintf(w, "event: hello\ndata: {\"head\":%d,\"view\":\"\"}\n\n", head)
	flusher.Flush()
	for {
		select {
		case frame := <-conn.out:
			fmt.Fprint(w, frame)
			flusher.Flush()
		case <-conn.drop:
			return
		case <-r.Context().Done():
			return
		}
	}
}

// index adds a record to the index and, when announce is true, tells every
// open stream a message was indexed.
func (b *talkBackend) index(scriptHex string, announce bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	seq := int64(len(b.records) + 1)
	txid := fmt.Sprintf("direct:%d", seq)
	if b.bareTxid != "" {
		txid, b.bareTxid = b.bareTxid, ""
	}
	b.records = append(b.records, map[string]any{
		"seq": seq, "txid": txid, "scriptHex": scriptHex,
	})
	if !announce {
		return
	}
	for conn := range b.conns {
		conn.out <- fmt.Sprintf("event: message\ndata: {\"seq\":%d}\n\n", seq)
		b.queued.Add(1)
	}
}

func (b *talkBackend) connections() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.connected
}

func (b *talkBackend) dropAll() {
	b.mu.Lock()
	defer b.mu.Unlock()
	for conn := range b.conns {
		close(conn.drop)
		delete(b.conns, conn)
	}
}

// talkWaitRun is one run of mw talk wait.
type talkWaitRun struct {
	done    chan struct{}
	out     bytes.Buffer
	errOut  bytes.Buffer
	armedAt time.Time
	// endedAt is when the wait's own goroutine saw mw talk wait return, so that
	// a bound on how soon it ended is judged on the wait's clock, not on when a
	// starved scenario goroutine got round to looking.
	endedAt time.Time
	// report is what mw talk wait returned: its own index-to-print time is the
	// wait's work, apart from how long the host took to hand it the event.
	report application.TalkWaitReport
	err    error
}

type talkWaitContext struct {
	home    string
	server  *httptest.Server
	backend *talkBackend
	keys    *postern.KeyFile
	client  *postern.HTTP
	mayor   string

	governorKey string
	memory      *apptest.FakeTracker
	mailbox     *apptest.FakeMailbox
	limit       time.Duration
	// partsTimer is the parts timer of the wait, held by the scenario: it goes
	// off when a step says so, never by the host's clock (partsheld.go).
	partsTimer *heldPartsTimer
	// limitTimer is the time limit of the wait, held by the scenario the same
	// way: it comes when the step that says so lets it (talk_wait_limitheld.go).
	limitTimer *heldLimitTimer

	run       *talkWaitRun
	lastEvent time.Time
	// ideas wires the wait to the Governor's Ideas only.
	ideas bool
	// clockAt, when not zero, is the clock Ideas only reads, in Unix seconds.
	clockAt atomic.Int64

	inboxOut   bytes.Buffer
	inboxCount int
}

// talkWaitSeq numbers the txids' payload ts so no two records are alike.
func (c *talkWaitContext) record(class, to, from, plaintext string, announce bool) error {
	cipher := apptest.NewFakeCipher()
	cipher.From = from
	ct, err := cipher.Encrypt(to, plaintext)
	if err != nil {
		return err
	}
	payload, err := json.Marshal(application.PosternPayload{
		V: 1, Kind: application.PosternMessageKind, Class: class, To: to, From: from, Ts: time.Now().Unix(), Ct: ct,
	})
	if err != nil {
		return err
	}
	script, err := postern.RecordScript(payload)
	if err != nil {
		return err
	}
	c.backend.index(hex.EncodeToString(*script), announce)
	if announce {
		c.lastEvent = time.Now()
	}
	return nil
}

// messageWithFiles indexes a message to the Mayor carrying text and that many
// jpeg pictures, and a voice note first when voice; the wait names them and
// never fetches them, so the backend holds no blobs.
func (c *talkWaitContext) messageWithFiles(text string, pictures int, voice bool) error {
	var files []*application.PosternAttachment
	if voice {
		files = append(files, &application.PosternAttachment{Hash: strings.Repeat("0", 64), Size: 10, Mime: "audio/webm"})
	}
	for n := 0; n < pictures; n++ {
		files = append(files, &application.PosternAttachment{Hash: strings.Repeat(fmt.Sprint(n+1), 64), Size: 10, Mime: "image/jpeg"})
	}
	msg := application.PosternThreadedMessage{Text: text, Attachments: files}
	if len(files) == 1 {
		msg.Attachment, msg.Attachments = files[0], nil
	}
	raw, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	return c.record("message", c.mayor, c.governorKey, string(raw), true)
}

func talkTurnPlaintext(id string, turn int, role, text, model string, cut bool) string {
	plain := map[string]any{"talk": map[string]any{"id": id, "turn": turn}, "text": text, "role": role}
	if model != "" {
		plain["model"] = model
	}
	if cut {
		plain["cut"] = true
	}
	raw, _ := json.Marshal(plain)
	return string(raw)
}

// callPlaintext is a section 21 call plaintext: a request or a ring carries
// text and a time, a later names the ring it puts off.
func callPlaintext(role, text, ringTxid string) string {
	plain := map[string]any{"role": role}
	if role == "later" {
		plain["ring_txid"] = ringTxid
	} else {
		plain["text"], plain["at"] = text, time.Now().Unix()
	}
	raw, _ := json.Marshal(plain)
	return string(raw)
}

// governorTurnAbout is a turn whose record carries an about field: what the
// talk was opened from.
func (c *talkWaitContext) governorTurnAbout(turn int, id, text, kind, aboutID, title string) error {
	var plain map[string]any
	_ = json.Unmarshal([]byte(talkTurnPlaintext(id, turn, "turn", text, "", false)), &plain)
	plain["about"] = map[string]any{"kind": kind, "id": aboutID, "title": title}
	raw, _ := json.Marshal(plain)
	return c.record("talk", c.mayor, c.governorKey, string(raw), true)
}

// talkPicture is the picture a turn carries in the feature.
const talkPicture = "the picture's jpeg bytes"

// governorTurnWithPicture is a turn whose record carries talkPicture as an
// image/jpeg attachment named name, sealed to the Mayor's key as the phone
// seals it; served is whether the backend holds its blob.
func (c *talkWaitContext) governorTurnWithPicture(turn int, id, text, name string, served, announce bool) error {
	sealed, err := apptest.NewFakeCipher().EncryptBytes(c.mayor, []byte(talkPicture))
	if err != nil {
		return err
	}
	raw, err := base64.StdEncoding.DecodeString(sealed)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(raw)
	hash := hex.EncodeToString(sum[:])
	if served {
		c.backend.mu.Lock()
		c.backend.blobs[hash] = raw
		c.backend.mu.Unlock()
	}
	var plain map[string]any
	_ = json.Unmarshal([]byte(talkTurnPlaintext(id, turn, "turn", text, "", false)), &plain)
	plain["attachment"] = map[string]any{"hash": hash, "size": len(raw), "mime": "image/jpeg", "name": name}
	encoded, _ := json.Marshal(plain)
	return c.record("talk", c.mayor, c.governorKey, string(encoded), announce)
}

// inboxDir is where the wait writes a turn's picture, as the postern inbox
// dir is for the real one.
func (c *talkWaitContext) inboxDir() string {
	return filepath.Join(c.home, "inbox")
}

func (c *talkWaitContext) governorTurn(turn int, id, text, model string, cut, announce bool) error {
	return c.record("talk", c.mayor, c.governorKey, talkTurnPlaintext(id, turn, "turn", text, model, cut), announce)
}

// InitializeTalkWaitScenario registers the steps of features/talk_wait.feature.
func InitializeTalkWaitScenario(ctx *godog.ScenarioContext) {
	c := &talkWaitContext{}

	ctx.Before(func(ctx context.Context, sc *godog.Scenario) (context.Context, error) {
		*c = talkWaitContext{}
		c.clockAt.Store(0)
		return ctx, nil
	})
	ctx.After(func(ctx context.Context, sc *godog.Scenario, err error) (context.Context, error) {
		if c.backend != nil {
			c.backend.dropAll()
		}
		if c.server != nil {
			c.server.CloseClientConnections()
			c.server.Close()
		}
		if c.home != "" {
			os.RemoveAll(c.home)
		}
		return ctx, nil
	})

	c.registerIdeasOnlySteps(ctx)
	ctx.Given(`^a postern backend that streams its events$`, c.aBackendThatStreams)
	ctx.Given(`^mw talk wait trusts "([^"]*)" as the Governor's key$`, func(key string) error {
		c.governorKey = key
		return nil
	})
	ctx.Given(`^mw talk wait has a time limit of (\d+) milliseconds$`, func(ms int) error {
		c.limit = time.Duration(ms) * time.Millisecond
		return nil
	})
	ctx.Given(`^mw talk wait comes to its time limit only when a step says so$`, func() error {
		c.limitTimer = &heldLimitTimer{backend: c.backend}
		return nil
	})
	ctx.Given(`^mw talk wait waits for the rest of a turn sent in parts until its timer is let go$`, func() error {
		c.partsTimer = &heldPartsTimer{}
		return nil
	})
	ctx.When(`^the parts timer of mw talk wait goes off once it holds every part indexed$`, c.letTheTimerGo)
	ctx.When(`^part (\d+) of (\d+) of the Governor's turn (\d+) of talk "([^"]*)" saying "([^"]*)" is indexed$`,
		func(part, parts, turn int, id, text string) error {
			plain := map[string]any{"talk": map[string]any{"id": id, "turn": turn}, "text": text, "role": "turn", "part": part, "parts": parts}
			raw, _ := json.Marshal(plain)
			if c.partsTimer != nil {
				c.partsTimer.indexed.Add(1)
			}
			return c.record("talk", c.mayor, c.governorKey, string(raw), true)
		})
	ctx.Given(`^mw talk wait's cursor is at the start of the index$`, func() error {
		return c.memory.SetNote(context.Background(), application.TalkWaitCursorKey, "0")
	})
	ctx.Given(`^mw talk wait is armed$`, c.arm)
	ctx.When(`^mw talk wait is armed again$`, c.arm)
	ctx.When(`^mw talk wait is armed$`, c.arm)

	ctx.When(`^the Governor's turn (\d+) of talk "([^"]*)" saying "([^"]*)" is indexed$`, func(turn int, id, text string) error {
		return c.governorTurn(turn, id, text, "", false, true)
	})
	ctx.When(`^the Governor's turn (\d+) of talk "([^"]*)" saying "([^"]*)" is indexed, on model "([^"]*)", cutting the last answer$`,
		func(turn int, id, text, model string) error {
			return c.governorTurn(turn, id, text, model, true, true)
		})
	ctx.When(`^the Governor's turn (\d+) of talk "([^"]*)" saying "([^"]*)" is indexed, about the (\w+) "([^"]*)" titled "([^"]*)"$`,
		func(turn int, id, text, kind, aboutID, title string) error {
			return c.governorTurnAbout(turn, id, text, kind, aboutID, title)
		})
	ctx.Given(`^the Governor's turn (\d+) of talk "([^"]*)" saying "([^"]*)" has been indexed$`, func(turn int, id, text string) error {
		return c.governorTurn(turn, id, text, "", false, false)
	})
	ctx.When(`^the Governor's turn (\d+) of talk "([^"]*)" saying "([^"]*)" is indexed, with the picture "([^"]*)"$`,
		func(turn int, id, text, name string) error {
			return c.governorTurnWithPicture(turn, id, text, name, true, true)
		})
	ctx.When(`^the Governor's turn (\d+) of talk "([^"]*)" saying "([^"]*)" is indexed, with the picture "([^"]*)" the backend will not serve$`,
		func(turn int, id, text, name string) error {
			return c.governorTurnWithPicture(turn, id, text, name, false, true)
		})
	ctx.Given(`^the Governor's turn (\d+) of talk "([^"]*)" saying "([^"]*)" has been indexed, with the picture "([^"]*)"$`,
		func(turn int, id, text, name string) error {
			return c.governorTurnWithPicture(turn, id, text, name, true, false)
		})
	ctx.When(`^mw talk wait's cursor is put back to the start of the index$`, func() error {
		return c.memory.SetNote(context.Background(), application.TalkWaitCursorKey, "0")
	})
	ctx.Then(`^the wait printed "([^"]*)" on the line after "([^"]*)"$`, func(line, above string) error {
		want := strings.ReplaceAll(above, "<inbox dir>", c.inboxDir()) + "\n" + strings.ReplaceAll(line, "<inbox dir>", c.inboxDir())
		if !strings.Contains(c.run.out.String(), want) {
			return fmt.Errorf("expected the wait to print %q, it printed:\n%s", want, c.run.out.String())
		}
		return nil
	})
	ctx.Then(`^the inbox dir holds "([^"]*)" with the picture's bytes$`, func(name string) error {
		got, err := os.ReadFile(filepath.Join(c.inboxDir(), name))
		if err != nil {
			return err
		}
		if string(got) != talkPicture {
			return fmt.Errorf("expected %s to hold %q, it holds %q", name, talkPicture, got)
		}
		return nil
	})
	ctx.Then(`^the inbox dir holds "([^"]*)" with the text "([^"]*)"$`, func(name, text string) error {
		got, err := os.ReadFile(filepath.Join(c.inboxDir(), name))
		if err != nil {
			return err
		}
		if string(got) != text {
			return fmt.Errorf("expected %s to hold %q, it holds %q", name, text, got)
		}
		return nil
	})
	ctx.Then(`^the backend was asked for the picture (\d+) times?$`, func(want int) error {
		c.backend.mu.Lock()
		got := c.backend.blobFetches
		c.backend.mu.Unlock()
		if got != want {
			return fmt.Errorf("expected the backend asked for the picture %d time(s), it was asked %d", want, got)
		}
		return nil
	})
	ctx.When(`^the Governor ends talk "([^"]*)"$`, func(id string) error {
		return c.record("talk", c.mayor, c.governorKey, talkTurnPlaintext(id, 9, "end", "", "", false), true)
	})
	ctx.When(`^a "([^"]*)" record to the Mayor is indexed$`, func(class string) error {
		return c.record(class, c.mayor, c.governorKey, class+" text", true)
	})
	ctx.When(`^a "message" record to the Mayor saying "([^"]*)" with (\d+) pictures? is indexed$`, func(text string, pictures int) error {
		return c.messageWithFiles(text, pictures, false)
	})
	ctx.When(`^a "message" record to the Mayor saying "([^"]*)" with (\d+) pictures? and a voice note is indexed$`, func(text string, pictures int) error {
		return c.messageWithFiles(text, pictures, true)
	})
	ctx.When(`^a "message" record to the Mayor saying "([^"]*)" lines "([^"]*)" is indexed$`, func(text, lines string) error {
		return c.record("message", c.mayor, c.governorKey, strings.ReplaceAll(lines, " / ", "\n"), true)
	})
	ctx.Given(`^a "([^"]*)" record to the Mayor has been indexed$`, func(class string) error {
		return c.record(class, c.mayor, c.governorKey, class+" text", false)
	})
	ctx.Given(`^(\d+) talk turns to another key have been indexed$`, func(n int) error {
		for i := 0; i < n; i++ {
			if err := c.record("talk", "another-key", c.governorKey, talkTurnPlaintext("talk-x", 1, "turn", "not for the Mayor", "", false), false); err != nil {
				return err
			}
		}
		return nil
	})
	ctx.When(`^a talk turn to another key is indexed$`, func() error {
		return c.record("talk", "another-key", c.governorKey, talkTurnPlaintext("talk-x", 1, "turn", "not for the Mayor", "", false), true)
	})
	ctx.When(`^a talk turn from "([^"]*)" to the Mayor is indexed$`, func(from string) error {
		return c.record("talk", c.mayor, from, talkTurnPlaintext("talk-x", 1, "turn", "not the Governor's", "", false), true)
	})
	ctx.When(`^a talk record with role "([^"]*)" from the Governor to the Mayor is indexed$`, func(role string) error {
		return c.record("talk", c.mayor, c.governorKey, talkTurnPlaintext("talk-x", 1, role, "not a turn", "", false), true)
	})
	ctx.When(`^the Governor's call request "([^"]*)" is indexed$`, func(text string) error {
		return c.record("call", c.mayor, c.governorKey, callPlaintext("request", text, ""), true)
	})
	ctx.When(`^the Governor's call request "([^"]*)" is indexed with the bare txid "([^"]*)"$`, func(text, txid string) error {
		c.backend.mu.Lock()
		c.backend.bareTxid = txid
		c.backend.mu.Unlock()
		return c.record("call", c.mayor, c.governorKey, callPlaintext("request", text, ""), true)
	})
	ctx.Then(`^mw talk wait remembered the Governor's newest record came by "([^"]*)"$`, func(channel string) error {
		got, err := c.memory.Note(context.Background(), application.TalkWaitChannelKey)
		if err != nil {
			return err
		}
		if got != channel {
			return fmt.Errorf("expected the remembered channel %q, got %q", channel, got)
		}
		return nil
	})
	ctx.Given(`^the Governor's call request "([^"]*)" has been indexed$`, func(text string) error {
		return c.record("call", c.mayor, c.governorKey, callPlaintext("request", text, ""), false)
	})
	ctx.When(`^the Governor's later on the ring "([^"]*)" is indexed$`, func(ring string) error {
		return c.record("call", c.mayor, c.governorKey, callPlaintext("later", "", ring), true)
	})
	ctx.When(`^a call request to another key is indexed$`, func() error {
		return c.record("call", "another-key", c.governorKey, callPlaintext("request", "not for the Mayor", ""), true)
	})
	ctx.When(`^a call request from "([^"]*)" to the Mayor is indexed$`, func(from string) error {
		return c.record("call", c.mayor, from, callPlaintext("request", "not the Governor's", ""), true)
	})
	ctx.When(`^the stream drops$`, func() error {
		before := c.backend.connections()
		c.backend.dropAll()
		return c.waitFor("the wait to open the stream again", func() bool { return c.backend.connections() > before })
	})
	ctx.Given(`^the Deputy has mailed the Mayor "([^"]*)"$`, func(subject string) error {
		return c.mail("deputy@desktop", subject)
	})
	ctx.Given(`^the Builder has mailed the Mayor "([^"]*)"$`, func(subject string) error {
		return c.mail("builder@desktop", subject)
	})

	ctx.Then(`^mw talk wait ends within (\d+) seconds?$`, c.endsWithin)
	ctx.Then(`^mw talk wait ends on the event$`, c.endsOnTheEvent)
	ctx.Then(`^mw talk wait is still waiting$`, c.stillWaiting)
	ctx.Then(`^the wait printed the notice "([^"]*)"$`, func(notice string) error {
		for _, line := range strings.Split(c.run.out.String(), "\n") {
			if strings.HasPrefix(line, "  channel ") && strings.HasSuffix(line, ", txid direct:1: "+notice) {
				return nil
			}
		}
		return fmt.Errorf("expected a notice line ending %q, the wait printed:\n%s", notice, c.run.out.String())
	})
	ctx.Then(`^the wait printed "([^"]*)"$`, func(text string) error {
		return c.printed(text, true)
	})
	ctx.Then(`^the wait did not print "([^"]*)"$`, func(text string) error {
		return c.printed(text, false)
	})
	ctx.Then(`^the wait printed an index-to-print time in milliseconds$`, func() error {
		if !regexp.MustCompile(`index-to-print \d+ ms`).MatchString(c.run.out.String()) {
			return fmt.Errorf("expected an index-to-print time in ms, it printed:\n%s", c.run.out.String())
		}
		return nil
	})

	ctx.When(`^mw postern inbox --unread-count is run against the backend$`, func() error {
		out, err := c.inbox(true)
		if err != nil {
			return err
		}
		n, err := strconv.Atoi(strings.TrimSpace(out))
		if err != nil {
			return fmt.Errorf("the unread count %q is not a number: %w", out, err)
		}
		c.inboxCount = n
		return nil
	})
	ctx.When(`^mw postern inbox is run against the backend$`, func() error {
		out, err := c.inbox(false)
		c.inboxOut.WriteString(out)
		return err
	})
	ctx.Then(`^the backend inbox counts (\d+) unread$`, func(want int) error {
		if c.inboxCount != want {
			return fmt.Errorf("expected %d unread, the inbox counted %d", want, c.inboxCount)
		}
		return nil
	})
	ctx.Then(`^the backend inbox printed "([^"]*)"$`, func(text string) error {
		if !strings.Contains(c.inboxOut.String(), text) {
			return fmt.Errorf("expected the inbox to print %q, it printed:\n%s", text, c.inboxOut.String())
		}
		return nil
	})
	ctx.Then(`^the backend inbox did not print "([^"]*)"$`, func(text string) error {
		if strings.Contains(c.inboxOut.String(), text) {
			return fmt.Errorf("expected the inbox not to print %q, it printed:\n%s", text, c.inboxOut.String())
		}
		return nil
	})
}

func (c *talkWaitContext) aBackendThatStreams() error {
	home, err := scenarioTempDir("", "mw-talk-wait-")
	if err != nil {
		return err
	}
	c.home = home
	c.keys = postern.New(filepath.Join(home, "postern.key"))
	if err := c.keys.Generate(); err != nil {
		return err
	}
	if c.mayor, _, err = c.keys.PublicKey(); err != nil {
		return err
	}
	c.backend = &talkBackend{conns: map[*talkConn]bool{}, blobs: map[string][]byte{}}
	c.server = httptest.NewServer(http.HandlerFunc(c.backend.handler))
	c.client = postern.NewHTTP(c.server.URL, c.keys)
	c.memory = apptest.NewFakeTracker()
	c.mailbox = apptest.NewFakeMailbox()
	return nil
}

func (c *talkWaitContext) mail(from, subject string) error {
	_, err := c.mailbox.Send(context.Background(), application.NewMessage{From: from, To: "mayor", Subject: subject, Body: subject + " body"})
	return err
}

// arm starts mw talk wait and waits for it to be on the stream, so that what a
// scenario indexes next is an event it is there to hear.
func (c *talkWaitContext) arm() error {
	before := c.backend.connections()
	run := &talkWaitRun{done: make(chan struct{}), armedAt: time.Now()}
	c.run = run
	var cipher application.Cipher = apptest.NewFakeCipher()
	if c.partsTimer != nil {
		cipher = c.partsTimer.watching(cipher)
	}
	wait := application.TalkWait{
		Stream:        c.client,
		Postern:       c.client,
		Cipher:        cipher,
		Keys:          c.keys,
		Memory:        c.memory,
		Mailbox:       c.mailbox,
		GovernorKey:   c.governorKey,
		AttachmentDir: c.inboxDir(),
		Limit:         c.limit,
		MinBackoff:    5 * time.Millisecond,
		MaxBackoff:    20 * time.Millisecond,
		Out:           &run.out,
		Err:           &run.errOut,
	}
	if c.partsTimer != nil {
		wait.PartsTimer = c.partsTimer.start
	}
	if c.limitTimer != nil {
		wait.LimitTimer = c.limitTimer.start
		wait.Stream = c.limitTimer.watching(c.client)
	}
	if wait.Limit == 0 {
		wait.Limit = time.Minute
	}
	if c.ideas {
		mode := c.ideasMode()
		wait.Ideas = &mode
		wait.Tracker = c.memory
		wait.Release = c.ideasRelease(&mode)
	}
	go func() {
		defer close(run.done)
		run.report, run.err = wait.Run(context.Background())
		run.endedAt = time.Now()
	}()
	return c.waitFor("the wait to open the stream", func() bool {
		select {
		case <-run.done:
			return true
		default:
		}
		return c.backend.connections() > before
	})
}

// talkWaitBudget is how long waitFor lets a condition come true. It is a ceiling,
// not a delay: the wait returns the moment the condition holds, so a generous
// one costs nothing when the host is quiet and keeps a loaded host from failing
// a scenario that only needed more time.
const talkWaitBudget = 30 * time.Second

// talkWaitLoadSlack is what a bound counted on the wall clock from the event
// is stretched by: a host under load starves the stream's goroutines for a
// second or more between the event and the wait hearing it.
const talkWaitLoadSlack = 5 * time.Second

func (c *talkWaitContext) waitFor(what string, ok func() bool) error {
	deadline := time.Now().Add(talkWaitBudget)
	for time.Now().Before(deadline) {
		if ok() {
			return nil
		}
		time.Sleep(2 * time.Millisecond)
	}
	return fmt.Errorf("timed out waiting for %s", what)
}

// endsWithin holds the wait to a bound counted from the last event sent (or the
// arming, when later), and judges it on when the wait itself returned; the wait's
// own reported time is held to the bound, the wall clock to the bound and the
// host's slack (talkWaitLoadSlack). It waits
// talkWaitBudget for a wait that is still going, so a loaded host
// that starves this goroutine, or the wait, fails nothing that ended in time.
func (c *talkWaitContext) endsWithin(seconds int) error {
	base := c.lastEvent
	if c.run.armedAt.After(base) {
		base = c.run.armedAt
	}
	bound := time.Duration(seconds) * time.Second
	select {
	case <-c.run.done:
	case <-time.After(talkWaitBudget):
		return fmt.Errorf("mw talk wait had not ended %d s after the event; so far it printed:\n%s%s",
			seconds, c.run.out.String(), c.run.errOut.String())
	}
	if c.run.err != nil {
		return fmt.Errorf("mw talk wait failed: %w\n%s", c.run.err, c.run.errOut.String())
	}
	// The wait's own work, where it reports it, is held to the bound itself.
	if own := c.run.report.IndexToPrint; own > bound {
		return fmt.Errorf("mw talk wait spent %s itself from the event to the print, past the %d s it is held to; it printed:\n%s%s",
			own.Round(time.Millisecond), seconds, c.run.out.String(), c.run.errOut.String())
	}
	// The wall clock from the event also counts the host handing the event to
	// the wait, which a loaded host stretches, so it gets the slack.
	if took := c.run.endedAt.Sub(base); took > bound+talkWaitLoadSlack {
		return fmt.Errorf("mw talk wait ended %s after the event, past the %d s it is held to (and %s of the host's slack); it printed:\n%s%s",
			took.Round(time.Millisecond), seconds, talkWaitLoadSlack, c.run.out.String(), c.run.errOut.String())
	}
	return nil
}

// endsOnTheEvent judges that the wait ended because of the last event sent, with
// no wall-clock bound: it ended, did not fail, and did not end before the event
// (a wait that counted the time before it, such as the ideas', would end on that
// time). How long after the event it ended is the host's load, not the subject,
// so a loaded host fails nothing that ended on the event.
func (c *talkWaitContext) endsOnTheEvent() error {
	select {
	case <-c.run.done:
	case <-time.After(talkWaitBudget):
		return fmt.Errorf("mw talk wait had not ended %s after the event; so far it printed:\n%s%s",
			talkWaitBudget, c.run.out.String(), c.run.errOut.String())
	}
	if c.run.err != nil {
		return fmt.Errorf("mw talk wait failed: %w\n%s", c.run.err, c.run.errOut.String())
	}
	if early := c.lastEvent.Sub(c.run.endedAt); early > 0 {
		return fmt.Errorf("mw talk wait ended %s before the event, so something else ended it; it printed:\n%s%s",
			early.Round(time.Millisecond), c.run.out.String(), c.run.errOut.String())
	}
	return nil
}

func (c *talkWaitContext) stillWaiting() error {
	select {
	case <-c.run.done:
		return fmt.Errorf("mw talk wait ended, it printed:\n%s%s", c.run.out.String(), c.run.errOut.String())
	case <-time.After(300 * time.Millisecond):
		return nil
	}
}

func (c *talkWaitContext) printed(text string, want bool) error {
	if got := strings.Contains(c.run.out.String(), text); got != want {
		if want {
			return fmt.Errorf("expected the wait to print %q, it printed:\n%s", text, c.run.out.String())
		}
		return fmt.Errorf("expected the wait not to print %q, it printed:\n%s", text, c.run.out.String())
	}
	return nil
}

// inbox runs mw postern inbox, or its --unread-count, against the backend,
// keeping its cursor in the same notes the wait keeps its own in, as the real
// ones do under bd.
func (c *talkWaitContext) inbox(unreadCount bool) (string, error) {
	var out bytes.Buffer
	inbox := application.PosternInbox{
		Postern:     c.client,
		Cipher:      apptest.NewFakeCipher(),
		Keys:        c.keys,
		Memory:      c.memory,
		GovernorKey: c.governorKey,
		Out:         &out,
	}
	var err error
	if unreadCount {
		_, err = inbox.UnreadCount(context.Background())
	} else {
		_, err = inbox.Run(context.Background())
	}
	return out.String(), err
}
