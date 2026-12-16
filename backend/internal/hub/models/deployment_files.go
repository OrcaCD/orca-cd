package models

import (
	"fmt"

	"github.com/OrcaCD/orca-cd/internal/hub/crypto"
	messages "github.com/OrcaCD/orca-cd/internal/proto"
	"google.golang.org/protobuf/proto"
)

type DeploymentFiles = map[string][]byte

func EncodeDeploymentFiles(files DeploymentFiles) (crypto.EncryptedBlob, error) {
	if len(files) == 0 {
		return "", nil
	}
	// Stable map ordering lets sync compare bundles fetched at different times.
	data, err := (proto.MarshalOptions{Deterministic: true}).Marshal(&messages.DeploymentFiles{Files: files})
	if err != nil {
		return "", fmt.Errorf("encode deployment files: %w", err)
	}
	return crypto.EncryptedBlob(data), nil
}

func DecodeDeploymentFiles(value crypto.EncryptedBlob) (DeploymentFiles, error) {
	if value == "" {
		return nil, nil
	}
	var files messages.DeploymentFiles
	if err := proto.Unmarshal([]byte(value), &files); err != nil {
		return nil, fmt.Errorf("decode deployment files: %w", err)
	}
	return files.GetFiles(), nil
}
