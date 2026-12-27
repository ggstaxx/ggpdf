package folio_test

import (
	"context"
	"sync"
	"testing"

	"github.com/abiriadev/ggpdf/folio"
)

func TestCloseWhileDrawing(t *testing.T) {
	for range 20 {
		doc, err := folio.Open("../internal/testdata/pages.pdf")
		if err != nil {
			t.Fatal(err)
		}
		var drawing sync.WaitGroup
		for range 8 {
			drawing.Go(func() {
				// Drawn whole, or told the document is closed.
				img, err := doc.Render(context.Background(), 0, 1)
				if (img == nil) == (err == nil) {
					t.Errorf("Render = %v, %v", img != nil, err)
				}
				doc.Links(context.Background(), 0)
			})
		}
		doc.Close()
		drawing.Wait()
		if _, err := doc.Render(context.Background(), 0, 1); err == nil {
			t.Fatal("a closed document drew a page")
		}
	}
}
