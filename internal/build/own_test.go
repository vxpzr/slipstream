package build

import (
	"os"
	"testing"
)

func TestOwnReleaseFile(t *testing.T) {
	data, err := os.ReadFile("../../" + File)
	if err != nil {
		t.Fatal(err)
	}
	if found, err := Parse(data); err != nil || len(found) != 2 {
		t.Error(found, err)
	}
}
