package escpos_test

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/Appforge-Solution/go-escpos"
)

func ExamplePreviewWithProfile() {
	profile := escpos.ProfileXprinter58
	p := escpos.New(nil, profile)
	raw, err := p.NewReceipt().Line("Árvíztűrő tükörfúrógép €").
		QR("https://example.org/42").Cut().Bytes()
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println(escpos.PreviewWithProfile(raw, profile))
	// Output:
	// Árvíztűrő tükörfúrógép €
	// [QR: https://example.org/42]
	// [CUT]
}

func TestNoJobSerialization(t *testing.T) {
	p := escpos.New(nil, escpos.ProfileEpsonTM58)
	for _, v := range []any{p, p.NewReceipt().Line("sample")} {
		if _, err := json.Marshal(v); err == nil {
			t.Fatal("unexpected JSON output")
		}
	}
}
