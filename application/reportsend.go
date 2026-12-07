package application

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"
)

// ReportSent is one mw report send that went out: the UTC day it covers, the
// moment, and the txid of the message.
type ReportSent struct {
	Day  string    `json:"day"`
	At   time.Time `json:"at"`
	Txid string    `json:"txid"`
}

// ReportSentLog is where mw remembers the days it has sent the report: Sent
// reads them oldest first, none and no error when nothing was sent; Record adds
// one. The real adapter is infrastructure/reportlog; the fake is
// apptest.FakeReportSentLog.
type ReportSentLog interface {
	Sent(ctx context.Context) ([]ReportSent, error)
	Record(ctx context.Context, sent ReportSent) error
}

// ReportPoster sends a message to the Governor and reports its txid; it is
// what PosternSend is to this use case.
type ReportPoster interface {
	Run(ctx context.Context, req PosternSendRequest) (string, error)
}

// FactoryReportSend is mw report send: it builds the phone-sized summary of the
// week from FactoryReport and posts it, as a plain message to the Factory
// channel, from the home only and at most once a UTC day.
type FactoryReportSend struct {
	// Report is the report the summary is made from; its Out is not used.
	Report FactoryReport
	// Home is the vault's home file, and Host this host's name: the report goes
	// out from the home alone.
	Home HomeFile
	Host string
	Sent ReportSentLog
	Post ReportPoster
	// Force sends again though today's report has gone; DryRun prints the
	// summary and sends and remembers nothing.
	Force, DryRun bool
	Now           func() time.Time
	Out           io.Writer
}

// Run sends the summary, and reports the txid; empty when nothing was sent.
func (s FactoryReportSend) Run(ctx context.Context) (string, error) {
	now := s.now()
	now = now.UTC()
	today := now.Format(LedgerDate)

	record, err := WhereIsHome(ctx, s.Home)
	if err != nil {
		return "", fmt.Errorf("mw report send: %w", err)
	}
	if record.Host != s.Host {
		s.printf("%s is home, not %s: the report goes out from the home only; nothing sent\n", record.Host, s.Host)
		return "", nil
	}

	report := s.Report
	report.Now = func() time.Time { return now }
	report.Out, report.JSON = nil, false
	report.Home, report.Here = s.Home, s.Host
	if s.DryRun {
		// A dry run writes nothing: no mail to the Mayor, no snapshot.
		report.Notes, report.Mailbox, report.Snapshots = nil, nil, nil
	}
	result, err := report.Run(ctx)
	if err != nil {
		return "", err
	}
	summary := fitSummary(result.Summary(), PosternPlaintextMax)
	if s.DryRun {
		s.printf("%s", summary)
		return "", nil
	}

	if !s.Force {
		sent, err := s.Sent.Sent(ctx)
		if err != nil {
			return "", fmt.Errorf("mw report send: the days sent: %w", err)
		}
		for _, was := range sent {
			if was.Day == today {
				s.printf("already sent today (%s) at %s, %s; --force sends again\n", today, was.At.UTC().Format("15:04:05Z"), was.Txid)
				return "", nil
			}
		}
	}

	txid, err := s.Post.Run(ctx, PosternSendRequest{Text: summary})
	if err != nil {
		return "", err
	}
	s.printf("%s\n", txid)
	if err := s.Sent.Record(ctx, ReportSent{Day: today, At: now, Txid: txid}); err != nil {
		return txid, fmt.Errorf("mw report send: the report went out (%s) but the day could not be remembered, so the next run will send again: %w", txid, err)
	}
	return txid, nil
}

// fitSummary is summary when it fits room bytes, which one Postern record
// carries (PosternPlaintextMax); else its first lines that fit, ending with a
// line saying how many it left out and that mw report prints them all. The
// summary is bounded by SummaryLines with two slow-making boxes, but each box
// beyond adds lines, so a factory with many has no bound (mw-gq6.1895).
func fitSummary(summary string, room int) string {
	if len(summary) <= room {
		return summary
	}
	lines := strings.Split(strings.TrimRight(summary, "\n"), "\n")
	more := func(n int) string {
		return fmt.Sprintf("... %d more lines not shown: mw report prints them all\n", n)
	}
	reserve := len(more(len(lines)))
	var b strings.Builder
	kept := 0
	for _, line := range lines {
		if b.Len()+len(line)+1+reserve > room {
			break
		}
		b.WriteString(line + "\n")
		kept++
	}
	b.WriteString(more(len(lines) - kept))
	return b.String()
}

func (s FactoryReportSend) printf(format string, args ...any) {
	if s.Out != nil {
		fmt.Fprintf(s.Out, format, args...)
	}
}

func (x FactoryReportSend) now() time.Time {
	if x.Now != nil {
		return x.Now()
	}
	return time.Now() //mw:realclock the default of the injected Now, used where none is set
}
