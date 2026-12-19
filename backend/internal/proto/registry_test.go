package messages

import (
	"strings"
	"testing"

	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
)

func TestProtoFilePaths(t *testing.T) {
	// Duplicate paths in the global registry can panic at startup, even across packages.
	pkg := (&ClientMessage{}).ProtoReflect().Descriptor().ParentFile().Package()
	protoregistry.GlobalFiles.RangeFilesByPackage(pkg, func(file protoreflect.FileDescriptor) bool {
		if !strings.HasPrefix(file.Path(), "orcacd_") {
			t.Errorf("registered protobuf path %q lacks the orcacd_ prefix", file.Path())
		}
		return true
	})
}
