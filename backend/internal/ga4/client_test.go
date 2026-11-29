package ga4

import (
	"testing"

	"github.com/renankeny/conversion-tracker/backend/internal/domain"
)

func TestBuildGA4Items_MultipleCSVAndSingleNumItems(t *testing.T) {
	multi := buildGA4Items(&domain.SendEventInput{
		ContentID:   "SKU-1, SKU-2, SKU-3",
		ContentName: "Camiseta, Calça, Tênis",
	})
	if len(multi) != 3 {
		t.Fatalf("expected 3 items, got %d: %+v", len(multi), multi)
	}
	if multi[0]["item_id"] != "SKU-1" || multi[0]["item_name"] != "Camiseta" {
		t.Fatalf("unexpected item 0: %+v", multi[0])
	}
	if multi[2]["item_id"] != "SKU-3" || multi[2]["item_name"] != "Tênis" {
		t.Fatalf("unexpected item 2: %+v", multi[2])
	}

	qty := 4
	single := buildGA4Items(&domain.SendEventInput{
		ContentID:   "SKU-9",
		ContentName: "Kit Especial",
		NumItems:    &qty,
	})
	if len(single) != 1 || single[0]["quantity"] != 4 {
		t.Fatalf("expected single item with quantity=4, got %+v", single)
	}
}
