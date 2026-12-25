package homecare

import "testing"

func TestAssetValidateAcceptsProductCategory(t *testing.T) {
	asset := &Asset{Name: "Detergente multiuso", Category: CategoryProduct}
	if err := asset.Validate(); err != nil {
		t.Fatalf("product category should be accepted: %v", err)
	}
	if asset.Name != "Detergente multiuso" {
		t.Fatalf("unexpected normalized product name: %q", asset.Name)
	}
}
