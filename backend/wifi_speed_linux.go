package main

import (
	"context"
	"encoding/binary"
	"net"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// iw 5.19 does not print all HE MCS maps from scan dumps. Use the same
// read-only nl80211 interface to get the original capability elements.
type wifiAttrs map[uint16][]byte

func wifiAttributes(raw []byte) wifiAttrs {
	attrs := wifiAttrs{}
	for len(raw) >= 4 {
		n := int(binary.NativeEndian.Uint16(raw))
		if n < 4 || n > len(raw) {
			return nil
		}
		key := binary.NativeEndian.Uint16(raw[2:]) & 0x3fff
		attrs[key] = raw[4:n]
		raw = raw[min(len(raw), (n+3)&^3):]
	}
	return attrs
}

func (a wifiAttrs) number(key uint16) int {
	if len(a[key]) != 4 {
		return -1
	}
	return int(binary.NativeEndian.Uint32(a[key]))
}

// Each query uses a private socket and consumes its entire multipart reply.
// Copy only requested attributes that outlive the current receive buffer.
func wifiQuery(ctx context.Context, family uint16, cmd byte, key uint16, value []byte,
	dump bool, visit func(wifiAttrs)) bool {
	fd, err := unix.Socket(unix.AF_NETLINK, unix.SOCK_RAW|unix.SOCK_CLOEXEC, unix.NETLINK_GENERIC)
	if err != nil {
		return false
	}
	defer unix.Close(fd)
	order := binary.NativeEndian
	request := make([]byte, 24)
	order.PutUint16(request[4:], family)
	flags := uint16(unix.NLM_F_REQUEST)
	if dump {
		flags |= unix.NLM_F_DUMP
	}
	order.PutUint16(request[6:], flags)
	order.PutUint32(request[8:], 1)
	request[16], request[17] = cmd, 1
	order.PutUint16(request[20:], uint16(4+len(value)))
	order.PutUint16(request[22:], key)
	request = append(request, value...)
	if cmd == unix.NL80211_CMD_GET_WIPHY && family != unix.GENL_ID_CTRL {
		request = order.AppendUint16(request, 4)
		request = order.AppendUint16(request, unix.NL80211_ATTR_SPLIT_WIPHY_DUMP)
	}
	order.PutUint32(request, uint32(len(request)))
	if unix.Sendto(fd, request, 0, &unix.SockaddrNetlink{Family: unix.AF_NETLINK}) != nil {
		return false
	}
	buf := make([]byte, 65536)
	deadline, _ := ctx.Deadline()
	for ctx.Err() == nil {
		wait := min(120*time.Millisecond, time.Until(deadline))
		if wait <= 0 {
			return false
		}
		timeout := unix.NsecToTimeval(wait.Nanoseconds())
		if unix.SetsockoptTimeval(fd, unix.SOL_SOCKET, unix.SO_RCVTIMEO, &timeout) != nil {
			return false
		}
		n, _, flags, addr, err := unix.Recvmsg(fd, buf, nil, 0)
		if err == unix.EINTR {
			continue
		}
		nl, ok := addr.(*unix.SockaddrNetlink)
		if err != nil || !ok || nl.Pid != 0 || flags&unix.MSG_TRUNC != 0 {
			return false
		}
		msgs, err := syscall.ParseNetlinkMessage(buf[:n])
		if err != nil {
			return false
		}
		for _, m := range msgs {
			if m.Header.Seq != 1 || m.Header.Flags&unix.NLM_F_DUMP_INTR != 0 {
				return false
			}
			if m.Header.Type == unix.NLMSG_DONE {
				return len(m.Data) == 0 || len(m.Data) >= 4 && order.Uint32(m.Data) == 0
			}
			if m.Header.Type != family || len(m.Data) < 4 {
				return false
			}
			visit(wifiAttributes(m.Data[4:]))
			if !dump {
				return true
			}
		}
	}
	return false
}

func (c *wifiCaps) readBand(band wifiAttrs) {
	if raw := band[unix.NL80211_BAND_ATTR_HT_CAPA]; len(raw) == 2 {
		c.htFlags = binary.NativeEndian.Uint16(raw)
		c.htMCS = append([]byte(nil), band[unix.NL80211_BAND_ATTR_HT_MCS_SET]...)
	}
	if raw := band[unix.NL80211_BAND_ATTR_VHT_CAPA]; len(raw) == 4 {
		c.vhtFlags = binary.NativeEndian.Uint32(raw)
		c.vhtMCS = append([]byte(nil), band[unix.NL80211_BAND_ATTR_VHT_MCS_SET]...)
	}
	for _, data := range wifiAttributes(band[unix.NL80211_BAND_ATTR_IFTYPE_DATA]) {
		caps := wifiAttributes(data)
		types := wifiAttributes(caps[unix.NL80211_BAND_IFTYPE_ATTR_IFTYPES])
		if _, ok := types[unix.NL80211_IFTYPE_STATION]; !ok {
			continue
		}
		if phy := caps[unix.NL80211_BAND_IFTYPE_ATTR_HE_CAP_PHY]; len(phy) > 0 {
			c.heWidths = phy[0]
			c.heMCS = append([]byte(nil), caps[unix.NL80211_BAND_IFTYPE_ATTR_HE_CAP_MCS_SET]...)
		}
	}
}

func readWiFiSpeed(parent context.Context, name, bssid string) float64 {
	ctx, cancel := context.WithTimeout(parent, 250*time.Millisecond)
	defer cancel()
	iface, err := net.InterfaceByName(name)
	if err != nil {
		return 0
	}
	var family uint16
	if !wifiQuery(ctx, unix.GENL_ID_CTRL, unix.CTRL_CMD_GETFAMILY, unix.CTRL_ATTR_FAMILY_NAME, []byte("nl80211\x00"), false, func(a wifiAttrs) {
		if id := a[unix.CTRL_ATTR_FAMILY_ID]; len(id) == 2 {
			family = binary.NativeEndian.Uint16(id)
		}
	}) || family <= unix.GENL_ID_CTRL {
		return 0
	}
	index := binary.NativeEndian.AppendUint32(nil, uint32(iface.Index))
	var info wifiAttrs
	if !wifiQuery(ctx, family, unix.NL80211_CMD_GET_INTERFACE, unix.NL80211_ATTR_IFINDEX, index, false, func(a wifiAttrs) { info = a }) {
		return 0
	}
	phy, freq := info[unix.NL80211_ATTR_WIPHY], info.number(unix.NL80211_ATTR_WIPHY_FREQ)
	width := info.number(unix.NL80211_ATTR_CHANNEL_WIDTH)
	ch := wifiChannel{width: map[int]int{
		unix.NL80211_CHAN_WIDTH_20: 20, unix.NL80211_CHAN_WIDTH_40: 40, unix.NL80211_CHAN_WIDTH_80: 80,
		unix.NL80211_CHAN_WIDTH_160: 160, unix.NL80211_CHAN_WIDTH_80P80: 160,
	}[width], split: width == unix.NL80211_CHAN_WIDTH_80P80}
	if len(phy) != 4 || ch.width == 0 {
		return 0
	}
	var band uint16
	switch {
	case freq >= 2400 && freq <= 2500:
		band = unix.NL80211_BAND_2GHZ
	case freq >= 4900 && freq < 5925:
		band = unix.NL80211_BAND_5GHZ
	case freq >= 5925 && freq <= 7125:
		band = unix.NL80211_BAND_6GHZ
	default:
		return 0
	}
	var local, ap wifiCaps
	if !wifiQuery(ctx, family, unix.NL80211_CMD_GET_SCAN, unix.NL80211_ATTR_IFINDEX, index, true, func(a wifiAttrs) {
		bss := wifiAttributes(a[unix.NL80211_ATTR_BSS])
		if bss.number(unix.NL80211_BSS_STATUS) != unix.NL80211_BSS_STATUS_ASSOCIATED ||
			bss.number(unix.NL80211_BSS_FREQUENCY) != freq || net.HardwareAddr(bss[unix.NL80211_BSS_BSSID]).String() != bssid {
			return
		}
		ap.parseIEs(bss[unix.NL80211_BSS_BEACON_IES])
		ap.parseIEs(bss[unix.NL80211_BSS_INFORMATION_ELEMENTS])
	}) {
		return 0
	}
	if !wifiQuery(ctx, family, unix.NL80211_CMD_GET_WIPHY, unix.NL80211_ATTR_WIPHY, phy, true, func(a wifiAttrs) {
		if a.number(unix.NL80211_ATTR_WIPHY) != info.number(unix.NL80211_ATTR_WIPHY) {
			return
		}
		bands := wifiAttributes(a[unix.NL80211_ATTR_WIPHY_BANDS])
		local.readBand(wifiAttributes(bands[band]))
	}) {
		return 0
	}
	return ch.estimate(local, ap)
}
