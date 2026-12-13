package models

import (
	"bytes"
	"testing"
)

func TestDeploymentFilesRoundTrip(t *testing.T) {
	const path = "config/raw.bin"
	content := []byte{0, 0xff, 0x80}
	encoded, err := EncodeDeploymentFiles(DeploymentFiles{path: content, "config/empty": {}})
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := DecodeDeploymentFiles(encoded)
	if err != nil || !bytes.Equal(decoded[path], content) {
		t.Fatalf("decoded files = %v, error = %v", decoded, err)
	}
	if empty, exists := decoded["config/empty"]; !exists || len(empty) != 0 {
		t.Fatal("empty file was lost")
	}
	reordered, err := EncodeDeploymentFiles(DeploymentFiles{"config/empty": {}, path: content})
	if err != nil || reordered != encoded {
		t.Fatalf("equivalent bundles have different encodings: %v", err)
	}
	if _, err := DecodeDeploymentFiles("invalid"); err == nil {
		t.Fatal("invalid stored data was accepted")
	}
}
