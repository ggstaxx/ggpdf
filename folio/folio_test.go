package folio_test

import (
	"testing"

	"github.com/ggstaxx/ggpdf/folio"
	"github.com/ggstaxx/ggpdf/internal/conformance"
)

func TestConformance(t *testing.T) { conformance.Run(t, folio.Open) }
