package main

import (
	"context"
	"encoding/binary"
	"math"
	"time"
)

// Only pollHardware owns this cache. Rates from individual packets never
// enter the estimate, including when capability data is temporarily absent.
type wifiSpeedCache struct {
	iface, bssid string
	mbps         float64
	next         time.Time
}

func (c *wifiSpeedCache) sample(ctx context.Context, link wifiLink, now time.Time,
	read func(context.Context, string, string) float64) float64 {
	if link.bssid == "" || link.iface == "" {
		*c = wifiSpeedCache{}
		return 0
	}
	if c.iface == link.iface && c.bssid == link.bssid && now.Before(c.next) {
		return c.mbps
	}
	*c = wifiSpeedCache{iface: link.iface, bssid: link.bssid, mbps: read(ctx, link.iface, link.bssid)}
	c.next = now.Add(30 * time.Second)
	if c.mbps == 0 {
		c.next = now.Add(4 * time.Second)
	}
	return c.mbps
}

// IEEE 802.11 capability elements use little endian fields even on a
// big endian host. For HE/VHT each stream has a two-bit MCS range.
type wifiCaps struct {
	htFlags       uint16
	htMCS         []byte
	vhtFlags      uint32
	vhtMCS, heMCS []byte
	heWidths      byte
}

func (c *wifiCaps) parseIEs(data []byte) {
	for len(data) >= 2 {
		id, size := data[0], int(data[1])
		if len(data) < 2+size {
			return
		}
		v := data[2 : 2+size]
		data = data[2+size:]
		switch {
		case id == 45 && size >= 26: // HT
			c.htFlags = binary.LittleEndian.Uint16(v)
			c.htMCS = append([]byte(nil), v[3:19]...)
		case id == 191 && size >= 12: // VHT
			c.vhtFlags = binary.LittleEndian.Uint32(v)
			c.vhtMCS = append([]byte(nil), v[4:12]...)
		case id == 255 && size >= 22 && v[0] == 35: // extension ID + 6 MAC + 11 PHY
			c.heWidths, c.heMCS = v[7], append([]byte(nil), v[18:]...)
		}
	}
}

type wifiChannel struct {
	width int
	split bool // 80+80 MHz uses a separate HE MCS map
}

func (c wifiCaps) heMap(ch wifiChannel) []byte {
	offset := 0
	if ch.width == 160 {
		if ch.split {
			if c.heWidths&0x10 == 0 {
				return nil
			}
			offset = 4
			if c.heWidths&0x08 != 0 {
				offset += 4
			}
		} else {
			if c.heWidths&0x08 == 0 {
				return nil
			}
			offset = 4
		}
	}
	if len(c.heMCS) < offset+4 {
		return nil
	}
	return c.heMCS[offset : offset+4]
}

// Pair each transmitter with the other endpoint's receiver. The ceiling is
// the best single direction, never the sum of simultaneous TX and RX.
func mappedRate(a, b []byte, txOffset, tones int, symbolUS float64, he bool) float64 {
	if len(a) < txOffset+2 || len(b) < txOffset+2 {
		return 0
	}
	best := 0.0
	for _, pair := range [][2][]byte{{a, b}, {b, a}} {
		tx := binary.LittleEndian.Uint16(pair[0][txOffset:])
		rx := binary.LittleEndian.Uint16(pair[1])
		for n := 1; n <= 8; n++ {
			send, receive := tx&3, rx&3
			tx, rx = tx>>2, rx>>2
			if send == 3 || receive == 3 {
				break
			}
			level := min(send, receive)
			// Coded bits per data subcarrier at MCS 7/8/9 or HE 7/9/11.
			bits := [...]float64{5, 6, 20.0 / 3}[level]
			if he {
				bits = [...]float64{5, 20.0 / 3, 25.0 / 3}[level]
			} else if tones == 52 && level == 2 && n%3 != 0 {
				bits = 6 // VHT MCS 9 is invalid for these NSS at 20 MHz.
			} else if tones == 468 && level == 2 && n == 3 || tones == 234 && level == 2 && n == 6 {
				bits = 6
			}
			best = max(best, float64(n*tones)*bits/symbolUS)
		}
	}
	return best
}

func (ch wifiChannel) estimate(local, ap wifiCaps) float64 {
	// Full-band single-user transmission with the shortest standard GI.
	heTones := map[int]int{20: 234, 40: 468, 80: 980, 160: 1960}[ch.width]
	if heTones == 0 {
		return 0
	}
	if rate := mappedRate(local.heMap(ch), ap.heMap(ch), 2, heTones, 13.6, true); rate > 0 {
		return math.Round(rate)
	}
	symbol := 4.0
	if ch.width <= 40 {
		sgi := map[int]uint16{20: 1 << 5, 40: 1 << 6}[ch.width]
		if local.htFlags&ap.htFlags&sgi != 0 {
			symbol = 3.6
		}
	} else {
		sgi := map[int]uint32{80: 1 << 5, 160: 1 << 6}[ch.width]
		if local.vhtFlags&ap.vhtFlags&sgi != 0 {
			symbol = 3.6
		}
	}
	tones := map[int]int{20: 52, 40: 108, 80: 234, 160: 468}[ch.width]
	if rate := mappedRate(local.vhtMCS, ap.vhtMCS, 4, tones, symbol, false); rate > 0 {
		return math.Round(rate)
	}
	// HT MCS 0–31 encode the number of spatial streams in groups of eight.
	if ch.width > 40 {
		return 0
	}
	best := 0.0
	for i := 0; i < min(4, len(local.htMCS), len(ap.htMCS)); i++ {
		common := local.htMCS[i] & ap.htMCS[i]
		for j, bits := range [...]float64{0.5, 1, 1.5, 2, 3, 4, 4.5, 5} {
			if common&(1<<j) != 0 {
				best = max(best, float64((i+1)*tones)*bits/symbol)
			}
		}
	}
	return math.Round(best)
}
