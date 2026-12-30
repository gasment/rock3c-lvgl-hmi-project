package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestCustomAssetsStayWithinAssetDirectory(t *testing.T) {
	g := testGateway(t)
	assets := t.TempDir()
	if err := os.WriteFile(filepath.Join(assets, "icon.svg"), []byte("<svg/>"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(g.data, "account.json"), filepath.Join(assets, "outside.json")); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(assets)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	g.assetRoot = root

	server := httptest.NewServer(g.routes())
	defer server.Close()
	for _, test := range []struct {
		file string
		auth bool
		code int
	}{
		{"icon.svg", false, 302},
		{"icon.svg", true, 200},
		{"outside.json", true, 0},
	} {
		req, err := http.NewRequest("GET", server.URL+"/assets/"+test.file, nil)
		if err != nil {
			t.Fatal(err)
		}
		if test.auth {
			req.AddCookie(&http.Cookie{Name: displayCookie, Value: g.displayKey})
		}
		client := *server.Client()
		client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		response, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(response.Body)
		response.Body.Close()
		matches := response.StatusCode == test.code
		if test.code == 0 {
			matches = response.StatusCode >= 400
		}
		if err != nil || !matches {
			t.Fatalf("%s auth=%v: code=%d, err=%v", test.file, test.auth, response.StatusCode, err)
		}
		if test.code == 200 && string(body) != "<svg/>" {
			t.Fatalf("wrong icon: %q", body)
		}
	}
}
