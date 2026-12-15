package parcel_test

import (
	"errors"
	"testing"

	hu "github.com/Appforge-Solution/laravel-go-hu-carriers/parcel"
)

func TestBuilder(t *testing.T) {
	base := hu.NewParcel("order").To(hu.Address{Name: "Example"}).Weighing(100)
	changed := base.WithCOD(500).WithValue(1000).WithSize("M").At(hu.PickupPoint{ID: "1"})
	if base.CODHUF != 0 || base.Point.ID != "" || changed.Validate() != nil {
		t.Fatal("builder should return independent requests")
	}
	for _, bad := range []hu.ParcelRequest{base.Weighing(0), base.WithCOD(-1), base.WithValue(-1), base.At(hu.PickupPoint{Name: "missing ID"}), base.To(hu.Address{})} {
		if !errors.Is(bad.Validate(), hu.ErrInvalidRequest) {
			t.Error("accepted invalid request")
		}
	}
}
