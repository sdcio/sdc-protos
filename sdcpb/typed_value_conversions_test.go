package sdcpb

import (
	"encoding/json"
	"reflect"
	"testing"

	"google.golang.org/protobuf/proto"
)

func decimalTV(digits int64, precision uint32) *TypedValue {
	return &TypedValue{
		Value: &TypedValue_DecimalVal{
			DecimalVal: &Decimal64{Digits: digits, Precision: precision},
		},
	}
}

func TestConvertJsonValueToTvDecimal64(t *testing.T) {
	slt := &SchemaLeafType{Type: "decimal64"}

	t.Run("matches ConvertDecimal64", func(t *testing.T) {
		for _, s := range []string{"1.5", "1.50", "2", "-0.5", ".75", "12.34"} {
			t.Run(s, func(t *testing.T) {
				want, err := ConvertDecimal64(s, slt)
				if err != nil {
					t.Fatalf("ConvertDecimal64: %v", err)
				}
				got, err := ConvertJsonValueToTv(s, slt)
				if err != nil {
					t.Fatalf("ConvertJsonValueToTv: %v", err)
				}
				if !proto.Equal(got, want) {
					t.Fatalf("got %v, want %v", got, want)
				}
			})
		}
	})

	t.Run("json.Number", func(t *testing.T) {
		want, err := ConvertDecimal64("12.34", slt)
		if err != nil {
			t.Fatalf("ConvertDecimal64: %v", err)
		}
		got, err := ConvertJsonValueToTv(json.Number("12.34"), slt)
		if err != nil {
			t.Fatalf("ConvertJsonValueToTv: %v", err)
		}
		if !proto.Equal(got, want) {
			t.Fatalf("got %v, want %v", got, want)
		}
	})

	t.Run("float64", func(t *testing.T) {
		got, err := ConvertJsonValueToTv(float64(1.5), slt)
		if err != nil {
			t.Fatalf("ConvertJsonValueToTv: %v", err)
		}
		if !proto.Equal(got, decimalTV(15, 1)) {
			t.Fatalf("got %v, want %v", got, decimalTV(15, 1))
		}
	})

	t.Run("unsupported or malformed", func(t *testing.T) {
		badInputs := []struct {
			name string
			d    any
		}{
			{"nil", nil},
			{"bool", true},
			{"int", 42},
			{"empty string", ""},
			{"non-numeric", "abc"},
			{"two dots", "1.2.3"},
		}
		for _, tc := range badInputs {
			t.Run(tc.name, func(t *testing.T) {
				d := tc.d
				defer func() {
					if r := recover(); r != nil {
						t.Fatalf("panic: %v", r)
					}
				}()
				_, err := ConvertJsonValueToTv(d, slt)
				if err == nil {
					t.Fatal("wanted error")
				}
			})
		}
	})
}

func TestXMLRegexConvert(t *testing.T) {

	tests := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "anchors become literals",
			in:   `^\d+$`,
			want: `\^\d+\$`,
		},
		{
			name: "already-escaped anchors stay escaped",
			in:   `foo\$bar`,
			want: `foo\$bar`,
		},
		{
			name: "caret in char class is left alone, dollar is escaped",
			in:   `[^\w]+$`,
			want: `[^\w]+\$`,
		},
		{
			name: "caret later inside char class is escaped",
			in:   `[a^b]`,
			want: `[a\^b]`,
		},
		{
			name: "caret escaped inside char class is escaped",
			in:   `[\^]`,
			want: `[\^]`,
		},
		{
			name: "caret in char class multiple times, dollar is escaped",
			in:   `[^a^b]`,
			want: `[^a\^b]`,
		},
		{
			name: "anchors preceded by a single back-slash stay escaped",
			in:   `\^test\$`,
			want: `\^test\$`,
		},
		{
			name: "empty string",
			in:   ``,
			want: ``,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := xmlRegexConvert(tt.in); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("XMLRegexConvert() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestValidateBitString(t *testing.T) {
	ref := []*Bit{
		{Name: "a", Position: 0},
		{Name: "b", Position: 0},
		{Name: "c", Position: 0},
	}

	tests := []struct {
		name  string
		input string
		want  bool
	}{
		{"empty string", "", true},
		{"exact match", "a b c", true},
		{"skipped middle", "a c", true},
		{"single first element", "a", true},
		{"single last element", "c", true},
		{"out of order", "a c b", false},
		{"wrong order overall", "b c a", false},
		{"unknown single element", "d", false},
		{"unknown element in valid", "a c d", false},
		{"duplicate token", "a a", false},
		{"leading / trailing spaces", "  a   b  ", true},
		{"input longer than schema", "a b c d", false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := validateBitString(tc.input, ref)
			if got != tc.want {
				t.Fatalf("validateBitString(%q) = %v, want %v", tc.input, got, tc.want)
			}
		})
	}
}

func TestConvertBits(t *testing.T) {
	slt := &SchemaLeafType{
		Bits: []*Bit{{Name: "a", Position: 0}, {Name: "b", Position: 1}, {Name: "c", Position: 2}},
	}
	sltEmpty := &SchemaLeafType{}

	sTv := func(s string) *TypedValue {
		return &TypedValue{Value: &TypedValue_StringVal{StringVal: s}}
	}

	type inStruct struct {
		value string
		slt   *SchemaLeafType
	}

	tests := []struct {
		name    string
		input   inStruct
		want    *TypedValue
		wantErr bool
	}{
		{
			"valid value",
			inStruct{"a b c", slt},
			sTv("a b c"),
			false,
		},
		{
			"invalid value",
			inStruct{"c b a", slt},
			nil,
			true,
		},
		{"empty schema, empty input",
			inStruct{"", sltEmpty},
			nil,
			true,
		},
		{"empty schema, non-empty input",
			inStruct{"a", sltEmpty},
			nil,
			true,
		},
		{"nil schema pointer",
			inStruct{"a", nil},
			nil,
			true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ConvertBits(tc.input.value, tc.input.slt)
			if tc.wantErr && err == nil {
				t.Fatalf("wanted error, got nil")
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("wanted no error, got %v", err)
			}
			if !proto.Equal(got, tc.want) {
				t.Fatalf("ConvertBits(%q, %q) = %v, want %v", tc.input.value, tc.input.slt, got, tc.want)
			}
		})
	}
}

func TestConvertJsonValueToTvIdentityrefQualifier(t *testing.T) {
	idType := &SchemaLeafType{
		Type:                "identityref",
		TypeName:            "crypto-alg",
		IdentityPrefixesMap: map[string]string{"rsa": "crypto-types"},
		ModulePrefixMap:     map[string]string{"rsa": "sdcio-identity-types"},
	}
	leafref := func(target *SchemaLeafType) *SchemaLeafType {
		return &SchemaLeafType{Type: "leafref", Leafref: "/a/b", LeafrefTargetType: target}
	}
	union := &SchemaLeafType{Type: "union", UnionTypes: []*SchemaLeafType{idType, {Type: "string"}}}

	wantID := &TypedValue{Value: &TypedValue_IdentityrefVal{IdentityrefVal: &IdentityRef{
		Value: "rsa", Prefix: "crypto-types", Module: "sdcio-identity-types",
	}}}
	wantStr := func(s string) *TypedValue {
		return &TypedValue{Value: &TypedValue_StringVal{StringVal: s}}
	}

	tests := []struct {
		name    string
		slt     *SchemaLeafType
		value   string
		want    *TypedValue
		wantErr bool
	}{
		{name: "bare", slt: idType, value: "rsa", want: wantID},
		{name: "module qualifier", slt: idType, value: "sdcio-identity-types:rsa", want: wantID},
		{name: "schema prefix qualifier", slt: idType, value: "crypto-types:rsa", want: wantID},
		{name: "wrong qualifier", slt: idType, value: "bogus:rsa", wantErr: true},
		{name: "unknown identity", slt: idType, value: "sdcio-identity-types:nope", wantErr: true},
		{name: "leafref chain with module qualifier", slt: leafref(leafref(idType)), value: "sdcio-identity-types:rsa", want: wantID},
		{name: "leafref chain with wrong qualifier", slt: leafref(idType), value: "bogus:rsa", wantErr: true},
		{name: "union falls through to string on wrong qualifier", slt: union, value: "bogus:rsa", want: wantStr("bogus:rsa")},
		{name: "union matches identityref on module qualifier", slt: union, value: "sdcio-identity-types:rsa", want: wantID},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ConvertJsonValueToTv(tt.value, tt.slt)
			if (err != nil) != tt.wantErr {
				t.Fatalf("ConvertJsonValueToTv() error = %v, wantErr %v", err, tt.wantErr)
			}
			if err == nil && !proto.Equal(got, tt.want) {
				t.Errorf("ConvertJsonValueToTv() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestTVFromStringIdentityrefQualifierUnchanged(t *testing.T) {
	idType := &SchemaLeafType{
		Type:                "identityref",
		TypeName:            "crypto-alg",
		IdentityPrefixesMap: map[string]string{"rsa": "crypto-types"},
		ModulePrefixMap:     map[string]string{"rsa": "sdcio-identity-types"},
	}
	// XML text conversion resolves the qualifier as a document-chosen namespace
	// alias, so TVFromString stays lenient; only JSON validates it.
	for _, value := range []string{"rsa", "sdcio-identity-types:rsa", "x:rsa", "bogus:rsa"} {
		got, err := TVFromString(idType, value, 0)
		if err != nil {
			t.Fatalf("TVFromString(%q) error = %v", value, err)
		}
		if got.GetIdentityrefVal().GetValue() != "rsa" {
			t.Errorf("TVFromString(%q) = %v, want identity rsa", value, got)
		}
	}
}
