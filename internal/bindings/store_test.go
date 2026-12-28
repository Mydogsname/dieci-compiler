package bindings

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"sync"
	"testing"
)

func TestConcurrentAttachIsNotLost(t *testing.T) {
	root := t.TempDir()
	commit := strings.Repeat("a", 40)
	sum := sha256.Sum256([]byte("code"))
	const workers = 16
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			lines := 1
			_, _, err := AddMany(root, []Input{{
				AnnotationID: "ann-test", CommitSHA: commit,
				Path: fmt.Sprintf("src/file-%02d.go", i), Relation: "implements",
				ContentSHA256: hex.EncodeToString(sum[:]), ByteLen: 4, LineCount: &lines,
			}})
			if err != nil {
				errs <- err
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	doc, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Bindings) != workers {
		t.Fatalf("lost bindings: got %d expected %d", len(doc.Bindings), workers)
	}
	seen := map[string]bool{}
	for _, binding := range doc.Bindings {
		if seen[binding.ID] {
			t.Fatalf("duplicate binding id %s", binding.ID)
		}
		seen[binding.ID] = true
	}
}
