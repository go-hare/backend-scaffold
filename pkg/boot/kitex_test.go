package boot

import "testing"

func TestNormalizeDialAddr(t *testing.T) {
	if got := normalizeDialAddr(":8888"); got != "127.0.0.1:8888" {
		t.Fatalf("got %s", got)
	}
	if got := normalizeDialAddr("10.0.0.2:8888"); got != "10.0.0.2:8888" {
		t.Fatalf("got %s", got)
	}
}

func TestKitexClientOptionsFromDirect(t *testing.T) {
	opts, err := KitexClientOptionsFrom(KitexClientSpec{DirectAddr: ":8888"})
	if err != nil {
		t.Fatal(err)
	}
	if len(opts) == 0 {
		t.Fatal("expected client options")
	}
	for _, addr := range []string{"0.0.0.0:8810", "[::]:8810", "127.0.0.1:0"} {
		if _, err := KitexClientOptionsFrom(KitexClientSpec{DirectAddr: addr}); err == nil {
			t.Errorf("接受不可拨号的直连地址 %q", addr)
		}
	}
	if _, err := KitexClientOptionsFrom(KitexClientSpec{}); err == nil {
		t.Fatal("empty direct addr should fail when consul is off")
	}
}
