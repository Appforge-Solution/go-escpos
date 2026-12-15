package escpos

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"reflect"
	"sync"
	"time"
)

// Printer serializes complete jobs. Create one Receipt per goroutine.
type Printer struct {
	writing   chan struct{}
	closed    chan struct{}
	closeOnce sync.Once
	w         io.Writer
	owned     io.Closer

	profile Profile
	settings
	err   error
	pages uint16
}

type settings struct {
	connect, write time.Duration
	fallback       Fallback
	utf8           *bool
}

// Option configures a printer.
type Option func(*settings)

// WithConnectTimeout sets the TCP dial timeout. Zero disables it.
func WithConnectTimeout(d time.Duration) Option { return func(s *settings) { s.connect = d } }

// WithWriteTimeout limits queue wait and writing together for each job. Zero disables it.
// A plain writer may finish after timeout. See Printer.PrintContext.
func WithWriteTimeout(d time.Duration) Option { return func(s *settings) { s.write = d } }

// WithFallback selects how to handle unsupported characters.
func WithFallback(f Fallback) Option { return func(s *settings) { s.fallback = f } }

// WithUTF8 overrides the profile's passthrough setting.
func WithUTF8(on bool) Option { return func(s *settings) { s.utf8 = &on } }

func nilValue(v any) bool {
	if v == nil {
		return true
	}
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return rv.IsNil()
	}
	return false
}

// New borrows w. A nil writer supports building and previewing bytes only.
// For deadline-capable writers each write replaces the prior write deadline
// and clears it to zero afterward. Give the printer exclusive use of w.
func New(w io.Writer, profile Profile, opts ...Option) *Printer {
	return newPrinter(w, profile, 0, opts)
}

const defaultWriteTimeout = 15 * time.Second

func newPrinter(w io.Writer, profile Profile, writeTimeout time.Duration, opts []Option) *Printer {
	p := &Printer{
		w:        w,
		profile:  profile.clone(),
		writing:  make(chan struct{}, 1),
		closed:   make(chan struct{}),
		settings: settings{connect: 5 * time.Second, write: writeTimeout},
	}
	for _, o := range opts {
		if o == nil {
			p.err = errors.New("escpos: nil option")
			return p
		}
		o(&p.settings)
	}
	if p.utf8 != nil {
		p.profile.UTF8 = *p.utf8
	}
	p.err = p.profile.validate()
	if p.connect < 0 || p.write < 0 || p.fallback > FallbackError {
		p.err = errors.New("escpos: invalid timeout or fallback")
	}
	for c := range p.profile.CodepageMap {
		p.pages |= 1 << c
	}
	return p
}

// ConnectTCP opens a TCP socket owned by the printer.
func ConnectTCP(addr string, profile Profile, opts ...Option) (*Printer, error) {
	return ConnectTCPContext(context.Background(), addr, profile, opts...)
}

// ConnectTCPContext uses ctx for dialing only.
func ConnectTCPContext(ctx context.Context, addr string, profile Profile, opts ...Option) (*Printer, error) {
	p := newPrinter(nil, profile, defaultWriteTimeout, opts)
	if p.err != nil {
		return nil, p.err
	}
	if ctx == nil {
		return nil, errors.New("escpos: missing context")
	}
	conn, err := (&net.Dialer{Timeout: p.connect}).DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("escpos: dial: %w", err)
	}
	p.w, p.owned = conn, conn
	return p, nil
}

// OpenDevice opens an existing writable device without creating or truncating it.
// Configure serial parameters separately. Opening a FIFO can block waiting
// for a reader. On macOS a FIFO write may block past its deadline even when
// SetWriteDeadline succeeds. Prefer a socket when cancellation is required.
func OpenDevice(path string, profile Profile, opts ...Option) (*Printer, error) {
	p := newPrinter(nil, profile, defaultWriteTimeout, opts)
	if p.err != nil {
		return nil, p.err
	}
	f, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		return nil, fmt.Errorf("escpos: device: %w", err)
	}
	p.w, p.owned = f, f
	return p, nil
}

// Close prevents new writes and closes an owned handle without waiting for
// the current write. Borrowed writers remain the caller's responsibility.
func (p *Printer) Close() error {
	var err error
	p.closeOnce.Do(func() {
		if p.closed != nil {
			close(p.closed)
		}
		if p.owned != nil {
			err = p.owned.Close()
		}
	})
	return err
}

// PrintContext sends a receipt built by p. Cancellation also interrupts a
// queued job. For deadline-aware writers it sets and then clears the write
// deadline. Other writers may finish after cancellation, holding the queue
// until Write returns. An error never guarantees that no bytes were sent.
func (p *Printer) PrintContext(ctx context.Context, r *Receipt) error {
	if ctx == nil {
		return errors.New("escpos: missing context")
	}
	if p == nil || r == nil || r.p != p || p.writing == nil {
		return errors.New("escpos: receipt must belong to this printer")
	}
	if err := r.validateJob(); err != nil {
		return err
	}
	// WithTimeout preserves an earlier caller deadline.
	if p.write > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, p.write)
		defer cancel()
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-p.closed:
		return io.ErrClosedPipe
	case p.writing <- struct{}{}:
	}
	releaseOnReturn := true
	defer func() {
		if releaseOnReturn {
			p.release()
		}
	}()
	// Multiple cases may have been ready when we acquired the slot.
	select {
	case <-p.closed:
		return io.ErrClosedPipe
	default:
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if nilValue(p.w) {
		return errors.New("escpos: no writer")
	}
	if w, ok := p.w.(writeDeadliner); ok {
		deadline, _ := ctx.Deadline()
		err := w.SetWriteDeadline(deadline)
		if err == nil {
			return p.writeWithDeadline(ctx, w, r.buf)
		}
		if !errors.Is(err, os.ErrNoDeadline) {
			return err
		}
	}
	if ctx.Done() == nil {
		return p.writeJob(r.buf)
	}
	// A plain io.Writer cannot be forcibly interrupted. Retain the slot and
	// a private snapshot so cancellation cannot interleave or mutate jobs.
	data := bytes.Clone(r.buf)
	result := make(chan error, 1)
	releaseOnReturn = false
	go func() {
		defer p.release()
		if err := ctx.Err(); err != nil {
			result <- err
			return
		}
		result <- p.writeJob(data)
	}()
	select {
	case err := <-result:
		return err
	case <-ctx.Done():
		return ctx.Err()
	case <-p.closed:
		return io.ErrClosedPipe
	}
}

func (p *Printer) release() { <-p.writing }

type writeDeadliner interface{ SetWriteDeadline(time.Time) error }

func (p *Printer) writeWithDeadline(ctx context.Context, w writeDeadliner, b []byte) error {
	interrupted := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		w.SetWriteDeadline(time.Now())
		close(interrupted)
	})
	err := ctx.Err()
	if err == nil {
		err = p.writeJob(b)
	}
	// Join the callback before clearing the deadline for the next receipt.
	if !stop() {
		<-interrupted
	}
	resetErr := w.SetWriteDeadline(time.Time{})
	if err == nil {
		return resetErr
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	// The I/O deadline can fire just before the context timer.
	if deadline, ok := ctx.Deadline(); ok && !time.Now().Before(deadline) && errors.Is(err, os.ErrDeadlineExceeded) {
		return context.DeadlineExceeded
	}
	return err
}

func (p *Printer) writeJob(b []byte) error {
	n, err := p.w.Write(b)
	if err != nil {
		return fmt.Errorf("escpos: write: %w", err)
	}
	if n != len(b) {
		return io.ErrShortWrite
	}
	return nil
}

// Format keeps writer internals out of diagnostic logs.
func (*Printer) Format(f fmt.State, verb rune) { io.WriteString(f, "escpos.Printer([redacted])") }

// MarshalJSON rejects serialization of a live transport.
func (*Printer) MarshalJSON() ([]byte, error) {
	return nil, errors.New("escpos: printers cannot be serialized as JSON")
}
