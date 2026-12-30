package main

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"sync"
	"time"
)

// One short-lived PCM stream per burst. Keep the pipe close to the playback
// clock: writing silence at the speed of the pipe adds tens of ms of latency.
const (
	tickRate   = 48000
	tickPeriod = 4 * time.Millisecond
	tickBytes  = tickRate * 4 * 4 / 1000 // stereo S16_LE, one 4 ms period
	tickIdle   = 96 * time.Millisecond
)

var tickPCM = sync.OnceValues(func() ([]byte, error) {
	raw, err := adminFiles.ReadFile("web/roller-tick.wav")
	if err != nil {
		return nil, err
	}
	pcm, rate, err := wavStereoPCM(raw, 100)
	if err != nil {
		return nil, err
	}
	if rate != tickRate || len(pcm) != 3*tickBytes {
		return nil, errors.New("滚轮音效格式错误")
	}
	return pcm, nil
})

type ratchetStream struct {
	ctx context.Context
	// Guard only the most recent unplayed detent and the idle/EOF boundary.
	mu      sync.Mutex
	pending time.Time
	gain    int
	drained bool

	// Reader-owned state.
	volume     int
	next, last time.Time
	pcm        []byte
	offset     int
	block      [tickBytes]byte
	rest       []byte
}

func (s *ratchetStream) offer(at time.Time, volume int) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.drained {
		return false
	}
	s.pending, s.gain = at, volume
	return true
}

func (s *ratchetStream) period(now time.Time) bool {
	if s.last.IsZero() {
		s.last = now
	}
	if s.offset >= len(s.pcm) {
		s.mu.Lock()
		at, gain := s.pending, s.gain
		s.pending = time.Time{}
		start := !at.IsZero() && now.Sub(at) < feedbackLifetime
		if !start && now.Sub(s.last) >= tickIdle {
			s.drained = true
			s.mu.Unlock()
			return false
		}
		s.mu.Unlock()
		if !start {
			clear(s.block[:])
			return true
		}
		s.volume, s.offset, s.last = gain, 0, now
	}
	samples := s.pcm[s.offset : s.offset+tickBytes]
	for i := 0; i < tickBytes; i += 2 {
		v := int16(binary.LittleEndian.Uint16(samples[i:]))
		binary.LittleEndian.PutUint16(s.block[i:], uint16(int(v)*s.volume/100))
	}
	s.offset += tickBytes
	return true
}

func (s *ratchetStream) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if s.ctx.Err() != nil {
		return 0, io.EOF
	}
	if len(s.rest) == 0 {
		if s.next.IsZero() {
			// Prime three periods so aplay can start with a short buffer.
			s.next = time.Now().Add(-2 * tickPeriod)
		}
		if delay := time.Until(s.next); delay > 0 {
			time.Sleep(delay)
		}
		now := time.Now()
		if s.ctx.Err() != nil || !s.period(now) {
			return 0, io.EOF
		}
		if now.Sub(s.next) > 3*tickPeriod {
			s.next = now
		}
		s.next = s.next.Add(tickPeriod)
		s.rest = s.block[:]
	}
	n := copy(p, s.rest)
	s.rest = s.rest[n:]
	return n, nil
}

func playRatchet(ctx context.Context, device string, s *ratchetStream) error {
	pcm, err := tickPCM()
	if err != nil {
		return err
	}
	s.pcm = pcm
	return playPCM(ctx, device, tickRate, s, "--period-size=192", "--buffer-size=768", "--start-delay=8000")
}
