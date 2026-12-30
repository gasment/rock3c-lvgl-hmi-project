package scene

import "math"

const Circular = 3

// SliderSpec is present only on the editor's single-value bar and slider.
// Older, unextended HTML widgets keep their original binary representation.
type SliderSpec struct {
	Min, Max, Step, Scale                                         int
	Orientation, Duration, Ease, GrowDuration, GrowEase, Interval int
	Timeout, WriteInterval, TouchExtend                           int
	BubbleText                                                    string
	BubbleTemplate                                                bool
	Bubble, Bound, Inside, NoKnob                                 bool
	Gap, Inset                                                    int
	Writable, Reverse, Realtime, Grow, Slide                      bool
	ArcStart, ArcSweep, ArcThickness                              int
	ArcRounded                                                    bool
}

func (s *SliderSpec) Extend(n *Node) {
	n.Slider = s
	if s.Orientation == Circular {
		n.Attrs["data-slider"] = "circular"
	}
	if !s.Writable {
		n.Attrs["data-widget"] = "bar"
	}
}

func (s *SliderSpec) valid(kind string) bool {
	if s.Orientation == Circular {
		if s.ArcStart < 0 || s.ArcStart > 359 || s.ArcSweep < 1 || s.ArcSweep > 360 ||
			s.ArcThickness < 1 || s.ArcThickness > 4096 || s.Inside || s.Inset != 0 {
			return false
		}
	} else if s.Orientation < 0 || s.Orientation > 2 || s.ArcStart != 0 || s.ArcSweep != 0 || s.ArcThickness != 0 || s.ArcRounded {
		return false
	}
	return (kind == "bar" && !s.Writable || kind == "slider" && s.Writable) &&
		s.Min >= math.MinInt32 && s.Max <= math.MaxInt32 && s.Min < s.Max && s.Max-s.Min <= math.MaxInt32 &&
		s.Step > 0 && s.Step <= s.Max-s.Min && (s.Scale == 1 || s.Scale == 10 || s.Scale == 100 || s.Scale == 1000) &&
		s.Duration >= 0 && s.Duration <= 10000 && s.Ease >= 0 && s.Ease <= 3 &&
		s.GrowDuration >= 0 && s.GrowDuration <= 10000 && s.GrowEase >= 0 && s.GrowEase <= 3 &&
		s.Interval >= 0 && s.Interval <= 86400000 && s.Timeout >= 1 && s.Timeout <= 600000 &&
		s.WriteInterval >= 1 && s.WriteInterval <= 60000 && s.TouchExtend >= 0 && s.TouchExtend <= 128 &&
		len(s.BubbleText) <= 1024 && (s.Writable || !s.BubbleTemplate && s.BubbleText == "") &&
		s.Inset >= 0 && s.Inset <= 4096 && (!(s.Inside || s.NoKnob) || s.Writable) &&
		s.Gap >= 0 && s.Gap <= 256 && (!s.Bubble || s.Writable) && !(s.Writable && s.Grow || !s.Writable && (s.Realtime || s.Slide))
}

func (s *SliderSpec) extended() bool {
	return s.Orientation == Circular || s.NoKnob || s.BubbleTemplate || s.BubbleText != ""
}

func (s *SliderSpec) write(put func(int), str func(string)) {
	flags := 0
	for i, b := range []bool{s.Reverse, s.Realtime, s.Grow, s.Slide, s.Bubble, s.BubbleTemplate, s.NoKnob} {
		if b {
			flags |= 1 << i
		}
	}
	for _, v := range []int{s.Min, s.Max, s.Step, s.Orientation, s.Duration, s.Ease, s.GrowDuration, s.GrowEase, s.Interval, s.Timeout, s.WriteInterval, s.TouchExtend, flags, s.Scale, s.Gap} {
		put(v)
	}
	if s.Inside && !s.NoKnob {
		put(s.Inset)
	} else if s.extended() {
		put(-1)
	}
	// Version 5 extends the fixed v4 header, before its length-prefixed caption.
	if s.Orientation == Circular {
		put(s.ArcStart)
		put(s.ArcSweep)
		put(s.ArcThickness)
		if s.ArcRounded {
			put(1)
		} else {
			put(0)
		}
	}
	if s.extended() {
		str(s.BubbleText)
	}
}
