package desktop

import (
	"errors"
	"testing"
)

func TestSystemStaticProxy(t *testing.T) {
	fixture := "<dictionary> {\n  ExceptionsList : <array> {\n    0 : *.test\n  }\n  HTTPSEnable : 1\n  HTTPSPort : 8080\n  HTTPSProxy : 127.0.0.1\n  SOCKSEnable : 1\n}\n"
	got, bypass, e := scutilProxy(fixture)
	if e != nil || got != "http://127.0.0.1:8080" || bypass != "*.test" {
		t.Fatal("unexpected macOS proxy")
	}
	if _, _, e = scutilProxy("ProxyAutoConfigEnable : 1\n"); !errors.Is(e, errAutoProxy) {
		t.Fatal("automatic config silently bypassed")
	}
}
