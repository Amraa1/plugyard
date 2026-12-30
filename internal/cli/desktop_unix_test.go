//go:build unix

package cli

import (
	"os"
	"testing"
)

func isolatePath(*testing.T) {}

// otherName gives a folder a second name, which leads to the same place.
func otherName(t *testing.T, folder string) string {
	link := folder + " link"
	if err := os.Symlink(folder, link); err != nil {
		t.Fatal(err)
	}
	return link
}
