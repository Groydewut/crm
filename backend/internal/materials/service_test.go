package materials

import "testing"

func TestValidDecimal(t *testing.T) {
	valid := []string{"0", "0.01", "1", "12.5000", "100000.25"}
	for _, value := range valid {
		if !validDecimal(value) {
			t.Errorf("validDecimal(%q) = false", value)
		}
	}
	invalidValues := []string{"", "-1", "+1", ".5", "1.", "01", "1,5", "1e3", " 1"}
	for _, value := range invalidValues {
		if validDecimal(value) {
			t.Errorf("validDecimal(%q) = true", value)
		}
	}
}

func TestValidPositiveDecimal(t *testing.T) {
	for _, value := range []string{"0.0001", "0.1", "1", "10.00"} {
		if !validPositiveDecimal(value) {
			t.Errorf("validPositiveDecimal(%q) = false", value)
		}
	}
	for _, value := range []string{"0", "0.0", "0.0000", "-1"} {
		if validPositiveDecimal(value) {
			t.Errorf("validPositiveDecimal(%q) = true", value)
		}
	}
}

func TestCompareDecimal(t *testing.T) {
	tests := []struct {
		a, b string
		want int
	}{{"1", "1.0", 0}, {"1.01", "1.1", -1}, {"2.0", "1.99", 1}, {"0.12", "0.1200", 0}, {"100", "99.99", 1}}
	for _, tt := range tests {
		if got := compareDecimal(tt.a, tt.b); got != tt.want {
			t.Errorf("compareDecimal(%q, %q) = %d, want %d", tt.a, tt.b, got, tt.want)
		}
	}
}

func TestValidateTier(t *testing.T) {
	valid := PriceTierInput{MinQuantity: "10", MaxQuantity: stringPtr("20"), UnitPrice: "225.50"}
	if err := validateTier(valid); err != nil {
		t.Fatalf("validateTier(valid) error = %v", err)
	}
	invalidRange := PriceTierInput{MinQuantity: "20", MaxQuantity: stringPtr("20"), UnitPrice: "225"}
	if err := validateTier(invalidRange); err == nil {
		t.Fatal("validateTier accepted an empty range")
	}
	invalidPrice := PriceTierInput{MinQuantity: "1", UnitPrice: "-10"}
	if err := validateTier(invalidPrice); err == nil {
		t.Fatal("validateTier accepted a negative price")
	}
}

func TestValidateHex(t *testing.T) {
	for _, value := range []string{"#000000", "#A1b2C3"} {
		if err := validateHex(&value); err != nil {
			t.Errorf("validateHex(%q) error = %v", value, err)
		}
	}
	for _, value := range []string{"000000", "#12345", "#GG0000"} {
		if err := validateHex(&value); err == nil {
			t.Errorf("validateHex(%q) accepted invalid color", value)
		}
	}
}

func stringPtr(value string) *string { return &value }

func TestValidNumericDecimalRespectsPrecisionAndScale(t *testing.T) {
	valid := []struct {
		value     string
		precision int
		scale     int
	}{
		{"99999.999", 8, 3},
		{"0.0001", 14, 4},
		{"9999999999.99", 12, 2},
	}
	for _, tt := range valid {
		if !validNumericDecimal(tt.value, tt.precision, tt.scale, true) {
			t.Errorf("validNumericDecimal(%q, %d, %d) = false", tt.value, tt.precision, tt.scale)
		}
	}
	invalidValues := []struct {
		value     string
		precision int
		scale     int
	}{
		{"1.0001", 8, 3},
		{"100000.000", 8, 3},
		{"1.001", 12, 2},
	}
	for _, tt := range invalidValues {
		if validNumericDecimal(tt.value, tt.precision, tt.scale, true) {
			t.Errorf("validNumericDecimal(%q, %d, %d) = true", tt.value, tt.precision, tt.scale)
		}
	}
}
