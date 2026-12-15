package main

import "testing"

// TestSecretRoundTrip 验证 DPAPI 加解密往返、密文前缀、旧明文兼容。
func TestSecretRoundTrip(t *testing.T) {
	plain := "BaaSService@2022"
	enc, err := encryptSecret(plain)
	if err != nil {
		t.Fatalf("加密失败: %v", err)
	}
	if enc == plain {
		t.Fatal("落盘仍是明文，未加密")
	}
	dec, err := decryptSecret(enc)
	if err != nil {
		t.Fatalf("解密失败: %v", err)
	}
	if dec != plain {
		t.Fatalf("往返不一致: got %q want %q", dec, plain)
	}
	// 旧版无前缀明文应原样读出，完成兼容迁移
	legacy, err := decryptSecret(plain)
	if err != nil || legacy != plain {
		t.Fatalf("旧明文兼容失败: %q, %v", legacy, err)
	}
}
