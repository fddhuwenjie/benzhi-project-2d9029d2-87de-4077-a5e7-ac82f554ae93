package main

import "testing"

func TestResolveAddressPriorityAndSafety(t *testing.T) {
	t.Setenv("PORT", "19123")
	address, err := resolveAddress("")
	if err != nil || address != "127.0.0.1:19123" {
		t.Fatalf("PORT address = %q, err = %v", address, err)
	}
	address, err = resolveAddress("127.0.0.1:19234")
	if err != nil || address != "127.0.0.1:19234" {
		t.Fatalf("flag address = %q, err = %v", address, err)
	}
	if _, err := resolveAddress("0.0.0.0:19081"); err == nil {
		t.Fatal("非回环地址应被拒绝")
	}
	t.Setenv("PORT", "not-a-port")
	if _, err := resolveAddress(""); err == nil {
		t.Fatal("无效 PORT 应被拒绝")
	}
}
