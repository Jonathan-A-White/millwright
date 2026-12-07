package apptest

import (
	"context"
	"fmt"
	"sync"

	"github.com/Jonathan-A-White/millwright/application"
)

// FakePosternSender is an application.PosternSender that sends nothing: it
// keeps each request it is asked to send, and answers with Err when set.
type FakePosternSender struct {
	mu   sync.Mutex
	sent []application.PosternSendRequest

	// Err, when set, is what every Run returns, the request not kept.
	Err error

	// RecordMax, when above zero, is the most bytes of text one request may
	// carry, as the real send refuses a message over one record
	// (application.PosternPlaintextMax): a longer one fails with that refusal.
	RecordMax int
}

// FakePosternSender satisfies the port.
var _ application.PosternSender = (*FakePosternSender)(nil)

// Run keeps req, or fails with Err.
func (f *FakePosternSender) Run(_ context.Context, req application.PosternSendRequest) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Err != nil {
		return "", f.Err
	}
	if f.RecordMax > 0 && len(req.Text) > f.RecordMax {
		return "", fmt.Errorf("mw postern send: the message is too long for one record (%d bytes of the %d a record carries): send it in shorter messages", len(req.Text), f.RecordMax)
	}
	f.sent = append(f.sent, req)
	return "fake-push-txid", nil
}

// Sent reports every request Run kept, oldest first.
func (f *FakePosternSender) Sent() []application.PosternSendRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]application.PosternSendRequest(nil), f.sent...)
}
