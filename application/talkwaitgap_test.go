package application_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/Jonathan-A-White/millwright/application"
)

// addPlain indexes a record of class from the Governor to the Mayor whose
// plaintext is plain, and returns its seq.
func (f *talkPosternFixture) addPlain(txid, class, plain string) int64 {
	f.t.Helper()
	ct, err := f.cipher.Encrypt(talkWaitMayorKey, plain)
	if err != nil {
		f.t.Fatal(err)
	}
	return f.postern.AddRecord(application.PosternRecord{
		Txid: txid, Class: class, To: talkWaitMayorKey, From: talkWaitGovernorKey, Ciphertext: ct,
	}).Seq
}

// Every kind of the Governor's post that lands while no wait is armed wakes the
// wait armed after it, at once, naming the post (mw-gq6.1815). A picture turn
// is printed with its image line.
func TestTalkWaitHearsEveryKindOfPostThatLandedBetweenTwoWaits(t *testing.T) {
	reply, _ := json.Marshal(map[string]any{"bead": "mw-abc", "answer": "A"})
	cases := []struct {
		name string
		add  func(f *talkPosternFixture) int64
		want []string
		// applied is the note the on-message hook wrote for the post while no
		// wait was armed, "" when the hook leaves the post to the Mayor.
		applied string
	}{
		{"text post", func(f *talkPosternFixture) int64 {
			return f.addMessage("direct:gap-text", "", "a plain post")
		}, []string{"new postern message", "direct:gap-text", "a plain post"}, ""},
		{"picture post", func(f *talkPosternFixture) int64 {
			return f.addFiles("direct:gap-pic", "the ping", "image/jpeg")
		}, []string{"new postern message", "direct:gap-pic", "the ping [carries 1 picture"},
			// A picture on the general thread is saved and noted by the hook: no
			// bead is commented on and no mail goes to the Mayor.
			"applied comment general txid direct:gap-pic"},
		{"picture turn", func(f *talkPosternFixture) int64 {
			seq, _ := f.addPictureTurn("direct:gap-turn", "the ping", "Shot.jpg", []byte("jpeg bytes"))
			return seq
		}, []string{"text: the ping", "image: ", "(Shot.jpg)"}, ""},
		{"card tap", func(f *talkPosternFixture) int64 {
			return f.addPlain("direct:gap-tap", "message", string(reply))
		}, []string{"new postern message", "direct:gap-tap"}, ""},
		{"thread reply", func(f *talkPosternFixture) int64 {
			return f.addReply("direct:gap-re", "", "direct:root", "an answer")
		}, []string{"new postern message", "direct:gap-re", "re direct:root"}, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newTalkPosternFixture(t)
			dir := t.TempDir()
			if printed := f.runInto(0, dir); !strings.Contains(printed, "No talk turn") {
				t.Fatalf("expected the first wait to end on its limit, got:\n%s", printed)
			}
			seq := c.add(f)
			if c.applied != "" {
				txid := strings.Fields(c.applied)[len(strings.Fields(c.applied))-1]
				if err := f.tracker.SetNote(context.Background(), application.PosternAppliedKey(txid), c.applied); err != nil {
					t.Fatal(err)
				}
			}

			printed := f.runInto(seq, dir)

			if strings.Contains(printed, "No talk turn") {
				t.Errorf("expected the wait armed after the post to wake on it, got:\n%s", printed)
			}
			for _, want := range c.want {
				if !strings.Contains(printed, want) {
					t.Errorf("expected %q in what was printed, got:\n%s", want, printed)
				}
			}
		})
	}
}
