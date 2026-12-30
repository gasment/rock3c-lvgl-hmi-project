package calendar

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/net/http/httpguts"
)

// API describes a single calendar request. The owner schedules retries and
// decides whether an offline result can replace an unsuccessful request.
type API struct {
	URL             string            `json:"url"`
	Method          string            `json:"method"`
	Headers         map[string]string `json:"headers"`
	Body            string            `json:"body"`
	Mapping         map[string]string `json:"mapping"`
	TimeoutMS       int               `json:"timeout_ms"`
	Retries         int               `json:"retries"`
	RetryIntervalMS int               `json:"retry_interval_ms"`
}

const responseLimit = 256 << 10

var calendarFields = []string{"lunar_year", "zodiac", "lunar_month", "lunar_day", "solar_term", "festival", "is_holiday", "is_workday"}
var jsonPath = regexp.MustCompile(`^([^.\[\]\s]+|\[[0-9]+\])(\.[^.\[\]\s]+|\[[0-9]+\])*$`)
var components = regexp.MustCompile(`[^.\[\]]+|\[[0-9]+\]`)

func dateFields(t time.Time) *strings.Replacer {
	return strings.NewReplacer("{date}", t.Format("2006-01-02"), "{year}", t.Format("2006"), "{month}", t.Format("01"), "{day}", t.Format("02"))
}

func (a API) Validate() error {
	if a.TimeoutMS < 200 || a.TimeoutMS > 30000 || a.Retries < 0 || a.Retries > 5 || a.RetryIntervalMS < 1000 || a.RetryIntervalMS > 3600000 {
		return errors.New("超时应为 200～30000 ms，重试 0～5 次，间隔 1000～3600000 ms")
	}
	if a.Method != "GET" && a.Method != "POST" {
		return errors.New("日历请求仅支持 GET 或 POST")
	}
	if a.Method == "GET" && a.Body != "" {
		return errors.New("GET 请求请清空 Body")
	}
	if len(a.URL) > 4096 || len(a.Headers) > 32 || len(a.Body) > 32<<10 {
		return errors.New("日历请求地址、请求头数量或 Body 超限")
	}
	u, err := url.Parse(dateFields(time.Now()).Replace(a.URL))
	if err != nil || u.Hostname() == "" || u.Scheme != "http" && u.Scheme != "https" || u.User != nil || u.Fragment != "" || strings.ContainsAny(u.Hostname(), "%\x00") || strings.ContainsAny(u.Path+u.RawQuery, "{}") {
		return errors.New("请填写 HTTP(S) 地址，禁止嵌入用户名密码、片段或未知占位符")
	}
	if _, err := url.ParseQuery(u.RawQuery); err != nil {
		return errors.New("日历 API 查询参数编码无效")
	}
	if p := u.Port(); p != "" {
		n, err := strconv.Atoi(p)
		if err != nil || n < 1 || n > 65535 {
			return errors.New("日历 API 端口无效")
		}
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if ip, e := netip.ParseAddr(host); e == nil && !remoteAddress(ip) || host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return errAddress
	}
	seen := make(http.Header)
	total := 0
	for k, v := range a.Headers {
		total += len(k) + len(v)
		name := http.CanonicalHeaderKey(k)
		if !httpguts.ValidHeaderFieldName(k) || !httpguts.ValidHeaderFieldValue(v) || seen[name] != nil || total > 16<<10 {
			return errors.New("请求头无效、重复或超过 16 KiB")
		}
		switch name {
		case "Host", "Content-Length", "Transfer-Encoding", "Connection", "Upgrade", "Trailer", "Proxy-Authorization", "Proxy-Connection", "Te", "Expect":
			return errors.New("不能覆盖 HTTP 连接或代理请求头")
		}
		seen.Set(name, v)
	}
	for name, path := range a.Mapping {
		if !slices.Contains(calendarFields, name) || len(path) > 256 || !jsonPath.MatchString(path) {
			return errors.New("映射字段或路径无效，例如 data.days[0].name")
		}
	}
	return nil
}

var nat64 = netip.MustParsePrefix("64:ff9b::/96")
var errAddress = errors.New("日历 API 不允许访问本机、链路本地或元数据服务")

func remoteAddress(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsGlobalUnicast() || ip.Zone() != "" {
		return false
	}
	if ip.Is4() {
		b := ip.As4()
		return b[0] != 0 && b[0] < 224 && ip.String() != "100.100.100.200" && ip.String() != "168.63.129.16"
	}
	return ip.String() != "fd00:ec2::254" && !nat64.Contains(ip)
}

// Resolve once, then dial the vetted literal address. Never hand the original
// name to a second resolver or environment proxy after checking the address.
func calendarDial(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return nil, err
	}
	local, err := net.InterfaceAddrs()
	if err != nil {
		return nil, err
	}
	own := map[netip.Addr]bool{}
	for _, a := range local {
		if prefix, e := netip.ParsePrefix(a.String()); e == nil {
			own[prefix.Addr().Unmap()] = true
		}
	}
	var d net.Dialer
	err = errAddress
	for _, ip := range ips {
		ip = ip.Unmap()
		if !remoteAddress(ip) || own[ip] {
			continue
		}
		var conn net.Conn
		conn, err = d.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		if err == nil {
			return conn, nil
		}
	}
	return nil, err
}

func (a API) Fetch(ctx context.Context, now time.Time) (map[string]any, any, error) {
	tr := &http.Transport{DialContext: calendarDial, DisableKeepAlives: true, MaxResponseHeaderBytes: 32 << 10}
	defer tr.CloseIdleConnections()
	return a.fetch(ctx, now, tr)
}

func (a API) fetch(ctx context.Context, now time.Time, tr http.RoundTripper) (map[string]any, any, error) {
	if err := a.Validate(); err != nil {
		return nil, nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(a.TimeoutMS)*time.Millisecond)
	defer cancel()
	replace := dateFields(now)
	body := replace.Replace(a.Body)
	req, err := http.NewRequestWithContext(ctx, a.Method, replace.Replace(a.URL), strings.NewReader(body))
	if err != nil {
		return nil, nil, errors.New("日历请求无效")
	}
	req.Header.Set("Accept", "application/json")
	if a.Method == "POST" {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range a.Headers {
		req.Header.Set(k, v)
	}
	client := http.Client{Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		if errors.Is(err, errAddress) {
			return nil, nil, errAddress
		}
		return nil, nil, apiFailure(ctx)
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return nil, nil, fmt.Errorf("日历 API 返回 HTTP %d", res.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, responseLimit+1))
	if err != nil {
		return nil, nil, apiFailure(ctx)
	}
	if len(b) > responseLimit {
		return nil, nil, errors.New("日历响应超过 256 KiB")
	}
	var data any
	if json.Unmarshal(b, &data) != nil {
		return nil, nil, errors.New("日历响应不是有效的 JSON")
	}
	secrets := a.requestSecrets(req.URL, body)
	if !secrets.scrub(data, 0) {
		return nil, nil, errors.New("日历请求字段过多或响应嵌套过深")
	}
	switch data.(type) {
	case map[string]any, []any:
	default:
		return nil, nil, errors.New("日历响应应为 JSON 对象或数组")
	}
	attrs, err := a.extract(data)
	return attrs, data, err
}

func apiFailure(ctx context.Context) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return errors.New("日历请求超时")
	}
	if ctx.Err() != nil {
		return context.Canceled
	}
	return errors.New("日历请求失败，请检查网络、证书和 API 地址")
}

func lookup(root any, path string) (any, bool) {
	for _, p := range components.FindAllString(path, -1) {
		if p[0] == '[' {
			items, ok := root.([]any)
			i, err := strconv.Atoi(p[1 : len(p)-1])
			if !ok || err != nil || i >= len(items) {
				return nil, false
			}
			root = items[i]
		} else {
			obj, ok := root.(map[string]any)
			if !ok {
				return nil, false
			}
			root, ok = obj[p]
			if !ok {
				return nil, false
			}
		}
	}
	return root, true
}

func (a API) extract(data any) (map[string]any, error) {
	out := map[string]any{}
	for _, name := range calendarFields {
		path := a.Mapping[name]
		if len(a.Mapping) == 0 {
			path = name
		} else if path == "" {
			continue
		}
		v, ok := lookup(data, path)
		if !ok {
			if len(a.Mapping) == 0 {
				continue
			}
			return nil, fmt.Errorf("未找到 %s 对应的 JSON 字段", name)
		}
		if name == "is_holiday" || name == "is_workday" {
			switch v {
			case true, float64(1), "1", "true":
				out[name] = true
			case false, float64(0), "0", "false":
				out[name] = false
			case nil:
				out[name] = nil
			default:
				return nil, fmt.Errorf("%s 需要布尔值、0、1 或 null", name)
			}
			continue
		}
		optional := name == "festival" || name == "solar_term"
		if optional && v == nil {
			v = ""
		}
		s, ok := v.(string)
		s = strings.TrimSpace(s)
		if !ok || (!optional && s == "") || utf8.RuneCountInString(s) > 128 || strings.IndexFunc(s, unicode.IsControl) >= 0 {
			return nil, fmt.Errorf("%s 需要不超过 128 字的有效文本", name)
		}
		out[name] = s
	}
	if len(out) == 0 {
		return nil, errors.New("响应中没有日历字段，请配置字段映射")
	}
	return out, nil
}

// Mask before extraction so a response echo cannot enter an entity or its
// persistent cache through a user-selected mapping.
type redacted struct{}

func (redacted) MarshalJSON() ([]byte, error) { return []byte(`"[已隐藏]"`), nil }

var credentialName = regexp.MustCompile(`(?i)(token|auth|pass(word|wd)?|secret|cookie|credential|signature|(^|[_-])key$|api[_-]?key|access[_-]?key|app[_-]?key|private[_-]?key|session|bearer)`)

type secrets map[string]bool

func (s secrets) add(v string) {
	v = strings.TrimSpace(v)
	if v != "" {
		s[v] = true
		if escaped := url.QueryEscape(v); escaped != v {
			s[escaped] = true
		}
		if escaped := url.PathEscape(v); escaped != v {
			s[escaped] = true
		}
	}
}

// Common endpoint names and dates from placeholders often reappear in
// response keys such as data. They carry no request secrets.
var publicComponent = regexp.MustCompile(`^(data|calendar|holidays?|festival|lunar|year|month|day|date|json|true|false|\d{4}(-\d\d(-\d\d)?)?)$`)

func (a API) requestSecrets(u *url.URL, body string) secrets {
	s := secrets{}
	for _, v := range a.Headers {
		s.add(v)
		if _, token, ok := strings.Cut(v, " "); ok {
			s.add(token)
		}
		for _, c := range strings.Split(v, ";") {
			if _, token, ok := strings.Cut(c, "="); ok {
				s.add(token)
			}
		}
	}
	for _, part := range strings.Split(u.Path, "/") {
		if len(part) >= 4 && !publicComponent.MatchString(part) && !slices.Contains(calendarFields, part) {
			s.add(part)
		}
	}
	if strings.Contains(u.RawQuery, "=") {
		s.add(u.RawQuery)
	}
	s.form(u.Query())
	if !publicComponent.MatchString(body) {
		s.add(body)
	}
	var d any
	if json.Unmarshal([]byte(body), &d) == nil {
		s.collect(d, 0, false)
	} else if body != "" {
		form, _ := url.ParseQuery(body)
		s.form(form)
	}
	return s
}

func (s secrets) form(fields url.Values) {
	for k, vs := range fields {
		for _, v := range vs {
			if len(v) >= 4 && !publicComponent.MatchString(v) || credentialName.MatchString(k) {
				s.add(v)
			}
		}
	}
}

func (s secrets) collect(v any, depth int, private bool) {
	if depth > 32 {
		return
	}
	switch x := v.(type) {
	case map[string]any:
		for k, v := range x {
			s.collect(v, depth+1, private || credentialName.MatchString(k))
		}
	case []any:
		for _, v := range x {
			s.collect(v, depth+1, private)
		}
	case string:
		if len(x) >= 4 && !publicComponent.MatchString(x) || private {
			s.add(x)
		}
	case float64:
		if private || x >= 10000 {
			s.add(strconv.FormatFloat(x, 'f', -1, 64))
		}
	}
}

func (s secrets) matches(v string) bool {
	if s[v] {
		return true
	}
	for key := range s {
		if len(key) >= 4 && strings.Contains(v, key) {
			return true
		}
	}
	return false
}

func (s secrets) scrub(v any, depth int) bool {
	if depth > 32 || len(s) > 256 {
		return false
	}
	sanitize := func(value any) (any, bool) {
		switch x := value.(type) {
		case string:
			if s.matches(x) {
				return redacted{}, true
			}
		case float64:
			if s.matches(strconv.FormatFloat(x, 'f', -1, 64)) {
				return redacted{}, true
			}
		default:
			return value, s.scrub(value, depth+1)
		}
		return value, true
	}
	switch x := v.(type) {
	case map[string]any:
		for k, v := range x {
			if s[k] || (len(k) >= 8 && s.matches(k) && !slices.Contains(calendarFields, k)) {
				delete(x, k)
				continue
			}
			if credentialName.MatchString(k) {
				x[k] = redacted{}
				continue
			}
			value, ok := sanitize(v)
			if !ok {
				return false
			}
			x[k] = value
		}
	case []any:
		for i, v := range x {
			value, ok := sanitize(v)
			if !ok {
				return false
			}
			x[i] = value
		}
	}
	return true
}
