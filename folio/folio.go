// Package folio opens PDF documents with Folio, a renderer written in Go.
//
// It starts at once, with nothing to compile or load, reads a page's text
// quickly and needs the least memory, which suits a preview and a search
// index. It only reads: a document cannot be changed through it. Against
// PDFium it draws some images in a CMYK color space in wrong colors.
package folio

import (
	"context"
	"errors"
	"fmt"
	"image"
	"io"
	"runtime"
	"sync"

	"github.com/abiriadev/ggpdf"
	"github.com/gen2brain/folio/pdf"
	"github.com/gen2brain/folio/raster"
)

type document struct {
	doc *pdf.Document

	// Folio lets go of what a page draws with when it closes, so a close
	// waits for the calls under way: the last of them closes the file.
	mu     sync.Mutex
	calls  int
	closed bool

	// drawing holds a place for each page being drawn, those given up on
	// included, which Folio draws to the end.
	drawing chan struct{}
}

var errClosed = errors.New("ggpdf/folio: closed")

// enter counts a call in, and leave counts it out.
func (d *document) enter() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return errClosed
	}
	d.calls++
	return nil
}

func (d *document) leave() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.calls--; d.calls == 0 && d.closed {
		d.doc.Close()
	}
}

// Open opens the PDF file at path.
func Open(path string) (ggpdf.Document, error) {
	return open(func() (*pdf.Document, error) { return pdf.Open(path) })
}

// OpenReader opens the PDF of size bytes that r reads, which is read as
// pages need it and must stay readable until the document is closed.
func OpenReader(r io.ReaderAt, size int64) (ggpdf.Document, error) {
	return open(func() (*pdf.Document, error) { return pdf.NewReader(r, size) })
}

// open turns a panic over a damaged file into an error, as with does.
func open(fn func() (*pdf.Document, error)) (_ ggpdf.Document, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("ggpdf/folio: %v", r)
		}
	}()
	doc, err := fn()
	if err != nil {
		return nil, fmt.Errorf("ggpdf/folio: %w", err)
	}
	return &document{doc: doc, drawing: make(chan struct{}, max(2, runtime.GOMAXPROCS(0)/2))}, nil
}

func (d *document) NumPages() int { return d.doc.NumPages() }

// Close lets go of the document. It does not wait for calls under way,
// which finish as they would have.
func (d *document) Close() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return nil
	}
	d.closed = true
	if d.calls > 0 {
		return nil
	}
	return d.doc.Close()
}

// with runs fn on a page of its own, which Folio allows beside other
// pages of the document, and turns a panic over a damaged file into an
// error.
func (d *document) with(ctx context.Context, page int, fn func(*pdf.Page) error) (err error) {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := d.enter(); err != nil {
		return err
	}
	defer d.leave()
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("ggpdf/folio: page %d: %v", page+1, r)
		}
	}()
	p, err := d.doc.Page(page)
	if err != nil {
		return fmt.Errorf("ggpdf/folio: page %d: %w", page+1, err)
	}
	if err := fn(p); err != nil {
		return fmt.Errorf("ggpdf/folio: page %d: %w", page+1, err)
	}
	return ctx.Err()
}

// shown is the page's area as it is shown at 72 dots per inch, which the
// positions Folio reports are already in.
func shown(p *pdf.Page) raster.Rect { return p.Matrix(72).ApplyRect(p.Bounds()) }

func (d *document) PageSize(page int) (size ggpdf.Size, err error) {
	err = d.with(context.Background(), page, func(p *pdf.Page) error {
		box := shown(p)
		size = ggpdf.Size{W: float64(box.X1 - box.X0), H: float64(box.Y1 - box.Y0)}
		return nil
	})
	return size, err
}

// Render draws a page. Folio cannot be stopped part way, so when ctx ends
// Render returns and the drawing finishes on its own, its place held until
// then: a page that takes long holds up only the others of its document.
func (d *document) Render(ctx context.Context, page int, scale float64) (*image.RGBA, error) {
	if scale <= 0 {
		return nil, errors.New("ggpdf/folio: scale must be positive")
	}
	select {
	case d.drawing <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	type drawn struct {
		img *image.RGBA
		err error
	}
	done := make(chan drawn, 1)
	go func() {
		defer func() { <-d.drawing }()
		var r drawn
		r.err = d.with(ctx, page, func(p *pdf.Page) (err error) {
			r.img, err = p.ImageDPI(72 * scale)
			return err
		})
		if r.err != nil {
			r.img = nil
		}
		done <- r
	}()
	select {
	case r := <-done:
		return r.img, r.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func rect(r raster.Rect) ggpdf.Rect {
	return ggpdf.R(float64(r.X0), float64(r.Y0), float64(r.X1), float64(r.Y1))
}

func (d *document) Text(ctx context.Context, page int) (*ggpdf.Text, error) {
	text := &ggpdf.Text{}
	err := d.with(ctx, page, func(p *pdf.Page) error {
		st, err := p.StructuredText()
		if err != nil {
			return err
		}
		for _, block := range st.Blocks {
			for _, line := range block.Lines {
				for _, ch := range line.Chars {
					text.Chars = append(text.Chars, ggpdf.Char{S: string(ch.Rune), Box: rect(ch.Quad.Bounds())})
				}
				// Lines carry no break of their own.
				text.Chars = append(text.Chars, ggpdf.Char{S: "\n"})
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return text, nil
}

// target is the place a link or an outline entry leads to. at is in the
// page space of the page it names, which Folio reports before that
// page's own transform.
func (d *document) target(page int, at raster.Point) ggpdf.Target {
	if page < 0 || page >= d.doc.NumPages() {
		return ggpdf.NoTarget
	}
	t := ggpdf.Target{Page: page}
	d.with(context.Background(), page, func(p *pdf.Page) error {
		q := p.Matrix(72).Apply(at)
		t.At, t.HasAt = ggpdf.Point{X: float64(q.X), Y: float64(q.Y)}, true
		return nil
	})
	return t
}

func (d *document) Links(ctx context.Context, page int) ([]ggpdf.Link, error) {
	var links []ggpdf.Link
	err := d.with(ctx, page, func(p *pdf.Page) error {
		for _, l := range p.Links() {
			links = append(links, ggpdf.Link{Area: rect(l.Rect), URI: l.URI, Target: d.target(l.Page, l.Point)})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return links, nil
}

func (d *document) Outline(ctx context.Context) (items []ggpdf.OutlineItem, err error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := d.enter(); err != nil {
		return nil, err
	}
	defer d.leave()
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("ggpdf/folio: outline: %v", r)
		}
	}()
	return d.outline(d.doc.Outline()), nil
}

func (d *document) outline(entries []pdf.Outline) []ggpdf.OutlineItem {
	if len(entries) == 0 {
		return nil
	}
	items := make([]ggpdf.OutlineItem, len(entries))
	for i, e := range entries {
		items[i] = ggpdf.OutlineItem{Title: e.Title, URI: e.URI, Target: d.target(e.Page, e.Point), Children: d.outline(e.Children)}
	}
	return items
}
