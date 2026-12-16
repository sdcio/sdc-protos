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

func TestConvertBoolean(t *testing.T) {
	bv := func(b bool) *TypedValue {
		return &TypedValue{Value: &TypedValue_BoolVal{BoolVal: b}}
	}
	tests := []struct {
		name    string
		input   string
		want    *TypedValue
		wantErr bool
	}{
		{"lowercase true", "true", bv(true), false},
		{"lowercase false", "false", bv(false), false},
		{"Title True", "True", bv(true), false},
		{"Title False", "False", bv(false), false},
		{"UPPER TRUE", "TRUE", bv(true), false},
		{"UPPER FALSE", "FALSE", bv(false), false},
		{"numeric 1", "1", bv(true), false},
		{"numeric 0", "0", bv(false), false},
		{"leading/trailing whitespace", " true ", bv(true), false},
		{"invalid", "yes", nil, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ConvertBoolean(tc.input, nil)
			if tc.wantErr && err == nil {
				t.Fatalf("wanted error, got nil")
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("wanted no error, got %v", err)
			}
			if !proto.Equal(got, tc.want) {
				t.Fatalf("ConvertBoolean(%q) = %v, want %v", tc.input, got, tc.want)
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
