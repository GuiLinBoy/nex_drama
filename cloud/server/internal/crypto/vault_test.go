package crypto

import (
	"bytes"
	"testing"
)

func TestVaultRoundTripAndAADBinding(t *testing.T) {
	key := bytes.Repeat([]byte{0x42}, 32)
	v, err := NewVault(key)
	if err != nil {
		t.Fatalf("NewVault: %v", err)
	}
	ct, err := v.Encrypt("sk-ml-secret-token-9999", "provider-1:api_key")
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	got, err := v.Decrypt(ct, "provider-1:api_key")
	if err != nil {
		t.Fatalf("Decrypt: %v", err)
	}
	if got != "sk-ml-secret-token-9999" {
		t.Fatalf("got %q, want original", got)
	}
	if _, err := v.Decrypt(ct, "provider-2:api_key"); err == nil {
		t.Fatalf("expected AAD mismatch decryption failure")
	}
	if mask := MaskKey("sk-ml-secret-token-9999"); mask != "sk-m****9999" {
		t.Fatalf("unexpected mask %q", mask)
	}
}
