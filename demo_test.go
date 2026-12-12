package main

import (
	"crypto/sha256"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLocalControls(t *testing.T) {
	r, e := newRunner()
	if e != nil {
		t.Fatal(e)
	}
	d := &desk{r: r}
	defer func() {
		if d.f != nil {
			d.f.close()
		}
	}()
	const host = "127.0.0.1:6789"
	h := d.handler(host, "/session")
	send := func(origin, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", "http://"+host+"/session", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", origin)
		w := httptest.NewRecorder()
		h(w, req)
		return w
	}
	if send("https://invalid.example", "{}").Code != 403 {
		t.Fatal("origin policy")
	}
	if send("http://"+host, "{\"X\":1001}").Code != 400 {
		t.Fatal("invalid coordinate")
	}
	for i, p := range []string{"{\"X\":1,\"Y\":125,\"Final\":true}", "{\"X\":500,\"Y\":800}", "{\"X\":234,\"Y\":789,\"Final\":true,\"Gap\":true}"} {
		w := send("http://"+host, p)
		var s readout
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &s) != nil || !s.Ack || s.Sequence != uint64(i+1) {
			t.Fatal(w.Body.String())
		}
		if i == 1 && s.State.Saved != "1,125" {
			t.Fatal("preview changed committed position")
		}
		if i == 2 && (s.State.Saved != "234,789" || s.Drops < 1) {
			t.Fatal(s)
		}
	}
}
func TestIssuedIdentity(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a"), filepath.Join(dir, "b")
	if exportID(a) != nil || exportID(b) != nil {
		t.Fatal("export")
	}
	if exportID(a) == nil {
		t.Fatal("identity overwrite")
	}
	if _, _, e := readIDs(a, b+".crt", "00"); e == nil {
		t.Fatal("pin")
	}
	if _, _, e := readIDs(a, b+".crt", certHash(t, b+".crt")); e != nil {
		t.Fatal(e)
	}
	if _, _, e := readIDs(a, a+".crt", certHash(t, a+".crt")); e == nil {
		t.Fatal("self as peer")
	}
}
func certHash(t *testing.T, name string) string {
	raw, e := os.ReadFile(name)
	if e != nil {
		t.Fatal(e)
	}
	block, _ := pem.Decode(raw)
	if block == nil {
		t.Fatal("PEM")
	}
	return fmt.Sprintf("%x", sha256.Sum256(block.Bytes))
}
