package secrets

import (
	"bytes"
	"testing"
)

func TestCredentialCiphertextIsBoundToSlot(t *testing.T) {
	box, err := NewBox(bytes.Repeat([]byte{7}, 32))
	if err != nil {
		t.Fatal(err)
	}
	value := []byte("unique-token-canary")
	data, err := box.Seal("procedure/principal/TOKEN/contract", value)
	if err != nil || bytes.Contains(data, value) {
		t.Fatalf("sealed data exposed value, err=%v", err)
	}
	if _, err := box.Open(box.KeyID(), "procedure/other/TOKEN/contract", data); err == nil {
		t.Fatal("ciphertext was accepted for another owner")
	}
	result, err := box.Open(box.KeyID(), "procedure/principal/TOKEN/contract", data)
	if err != nil || !bytes.Equal(result, value) {
		t.Fatalf("open failed: %v", err)
	}
}
