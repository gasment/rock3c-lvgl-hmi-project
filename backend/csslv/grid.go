package csslv

import (
	"fmt"
	"strconv"
	"strings"
)

// GridFraction parses a single weighted track, including the fr suffix.
func GridFraction(track string) (int, error) {
	weight, err := strconv.Atoi(strings.TrimSuffix(track, "fr"))
	if !strings.HasSuffix(track, "fr") || err != nil || weight < 1 || weight > 99 {
		return 0, fmt.Errorf("fr 权重需要 1～99 的整数")
	}
	return weight, nil
}

// GridTracks is shared by editor placement and native style compilation.
// Tracks encode pixels, -1..-99 fractional weights, and -100 content sizing.
func GridTracks(v string) ([]string, error) {
	var tracks []string
	for _, track := range split(v, ' ') {
		count := 1
		if strings.HasPrefix(track, "repeat(") && strings.HasSuffix(track, ")") {
			args := split(track[7:len(track)-1], ',')
			if len(args) != 2 {
				return nil, unsupported()
			}
			count, _ = strconv.Atoi(args[0])
			track = args[1]
		}
		if count < 1 || count > 64-len(tracks) {
			return nil, fmt.Errorf("网格每轴需要 1～64 条轨道")
		}
		var n int
		if track == "auto" {
			n = -100
		} else if strings.HasSuffix(track, "fr") {
			weight, err := GridFraction(track)
			if err != nil {
				return nil, err
			}
			n = -weight
		} else {
			size, e := Convert("size", track)
			if e != nil {
				return nil, e
			}
			n = size.(int)
		}
		for range count {
			tracks = append(tracks, strconv.Itoa(n))
		}
	}
	if len(tracks) == 0 {
		return nil, unsupported()
	}
	return tracks, nil
}

// GridCell returns a one-based start and a positive span.
func GridCell(v string) (int, int, error) {
	parts := strings.Split(v, "/")
	n, e := strconv.Atoi(strings.TrimSpace(parts[0]))
	if e != nil || n < 1 || n > 255 || len(parts) > 2 {
		return 0, 0, unsupported()
	}
	span := 1
	if len(parts) == 2 {
		end := strings.TrimSpace(parts[1])
		span, e = strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(end, "span ")))
		if !strings.HasPrefix(end, "span ") {
			span -= n
		}
		if e != nil || span < 1 || span > 255 {
			return 0, 0, unsupported()
		}
	}
	return n, span, nil
}
