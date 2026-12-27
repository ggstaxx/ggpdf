package ggpdf_test

import (
	"testing"

	"github.com/abiriadev/ggpdf"
	"github.com/abiriadev/ggpdf/folio"
)

func TestSized(t *testing.T) {
	doc, err := folio.Open("internal/testdata/pages.pdf")
	if err != nil {
		t.Fatal(err)
	}
	sized := ggpdf.Sized(doc)
	want := make([]ggpdf.Size, sized.NumPages())
	for i := range want {
		want[i], _ = doc.PageSize(i)
	}
	// Known once made, the file or not.
	sized.Close()
	for i, w := range want {
		if got, err := sized.PageSize(i); err != nil || got != w {
			t.Fatalf("PageSize(%d) = %v, %v; want %v", i, got, err, w)
		}
	}
}
