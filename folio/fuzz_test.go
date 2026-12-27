package folio_test

import (
	"bytes"
	"context"
	"math"
	"os"
	"testing"

	"github.com/abiriadev/ggpdf/folio"
)

// FuzzOpen holds a damaged file to an error, never a panic, from opening it
// through drawing its pages.
func FuzzOpen(f *testing.F) {
	for _, name := range []string{"coordinates", "lines", "pages"} {
		data, err := os.ReadFile("../internal/testdata/" + name + ".pdf")
		if err != nil {
			f.Fatal(err)
		}
		f.Add(data)
	}
	f.Add([]byte("%PDF-1.7\n"))
	f.Fuzz(func(t *testing.T, data []byte) {
		doc, err := folio.OpenReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			return
		}
		defer doc.Close()
		for page := range min(doc.NumPages(), 3) {
			size, err := doc.PageSize(page)
			if err != nil || !(size.W > 0 && size.H > 0) {
				continue
			}
			// No more pixels than a view would ask for, scaled down.
			scale := min(1, math.Sqrt((1<<20)/(size.W*size.H)))
			doc.Render(context.Background(), page, scale)
			doc.Text(context.Background(), page)
		}
	})
}
