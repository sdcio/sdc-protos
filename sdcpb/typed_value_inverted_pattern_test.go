package sdcpb

import "testing"

// Patterns of the SR Linux 25.10.3 models.
const (
	ipv4Pattern           = `(([0-9]|[1-9][0-9]|1[0-9][0-9]|2[0-4][0-9]|25[0-5])\.){3}([0-9]|[1-9][0-9]|1[0-9][0-9]|2[0-4][0-9]|25[0-5])`
	ipv4NotUnicastPattern = `(0|127|22[4-9]|2[3-5][0-9])\..*`
	ipv6Pattern           = `((:|[0-9a-fA-F]{0,4}):)([0-9a-fA-F]{0,4}:){0,5}((([0-9a-fA-F]{0,4}:)?(:|[0-9a-fA-F]{0,4}))|(((25[0-5]|2[0-4][0-9]|[01]?[0-9]?[0-9])\.){3}(25[0-5]|2[0-4][0-9]|[01]?[0-9]?[0-9])))`
	ipv6NotUnicastPattern = `[0:]+1?|([fF][fF][0-9a-fA-F][0-9a-fA-F].*)`
	clusterIDZeroPattern  = `^[0.]+$`
	ipv6NotGlobalPattern  = `(ff|fe80).*|::|::1`
)

func stringType(patterns ...*SchemaPattern) *SchemaLeafType {
	return &SchemaLeafType{Type: "string", Patterns: patterns}
}

func TestConvertString_InvertedPattern(t *testing.T) {
	normal := func(p string) *SchemaPattern { return &SchemaPattern{Pattern: p} }
	inverted := func(p string) *SchemaPattern { return &SchemaPattern{Pattern: p, Inverted: true} }

	types := map[string]*SchemaLeafType{
		"ipv4":             stringType(inverted(ipv4NotUnicastPattern)),
		"ipv4 with normal": stringType(normal(ipv4Pattern), inverted(ipv4NotUnicastPattern)),
		"ipv6":             stringType(inverted(ipv6NotUnicastPattern)),
		"ipv6 with normal": stringType(normal(ipv6Pattern), inverted(ipv6NotUnicastPattern)),
		"inverted first":   stringType(inverted(ipv6NotUnicastPattern), normal(ipv6Pattern)),
		"alternatives":     stringType(inverted(ipv6NotGlobalPattern)),
		"cluster-id":       stringType(normal(ipv4Pattern), inverted(clusterIDZeroPattern)),
		"zero":             stringType(inverted(`[0.]+`)),
		"any":              stringType(inverted(`a.*`)),
	}
	union := func(members ...string) *SchemaLeafType {
		u := &SchemaLeafType{Type: "union"}
		for _, m := range members {
			u.UnionTypes = append(u.UnionTypes, types[m])
		}
		return u
	}
	types["union"] = union("ipv4 with normal", "ipv6 with normal")
	types["cluster-id union"] = &SchemaLeafType{Type: "union", UnionTypes: []*SchemaLeafType{{Type: "uint32"}, types["cluster-id"]}}

	tests := []struct {
		typ    string
		value  string
		accept bool
	}{
		{"ipv4", "10.0.0.1", true},
		{"ipv4", "11.1.1.1", true},
		{"ipv4", "0.0.0.0", false},
		{"ipv4", "127.0.0.1", false},
		{"ipv4", "224.0.0.1", false},
		{"ipv4 with normal", "10.0.0.1", true},
		{"ipv4 with normal", "11.1.1.1", true},
		{"ipv4 with normal", "0.0.0.0", false},
		{"ipv4 with normal", "no address", false},
		{"ipv6", "2001:db8::53", true},
		{"ipv6", "::", false},
		{"ipv6", "::1", false},
		{"ipv6", "ff02::1", false},
		{"ipv6 with normal", "2001:db8::53", true},
		{"ipv6 with normal", "::1", false},
		{"ipv6 with normal", "no address", false},
		{"inverted first", "2001:db8::53", true},
		{"inverted first", "::", false},
		// The group has to hold all alternatives, not only the first and the last.
		{"alternatives", "2001:db8::1", true},
		{"alternatives", "::", false},
		{"alternatives", "::1", false},
		{"alternatives", "fe80::1", false},
		{"cluster-id", "1.1.1.1", true},
		{"cluster-id", "10.0.0.1", true},
		{"zero", "0.0.0.0", false},
		{"zero", "10.0.0.1", true},
		// The line feed belongs to the value, so the pattern does not match all of it.
		{"zero", "0.0.0.0\n", true},
		{"any", "abc", false},
		{"any", "bac", true},
		{"union", "10.0.0.1", true},
		{"union", "2001:db8::53", true},
		{"union", "0.0.0.0", false},
		{"union", "::1", false},
		{"cluster-id union", "1.1.1.1", true},
	}
	for _, tt := range tests {
		t.Run(tt.typ+"/"+tt.value, func(t *testing.T) {
			tv, err := TVFromString(types[tt.typ], tt.value, 0)
			if accepted := err == nil; accepted != tt.accept {
				t.Fatalf("accepted = %t, want %t (error: %v)", accepted, tt.accept, err)
			}
			if tt.accept && tv.GetStringVal() != tt.value {
				t.Errorf("got %v, want the string %q", tv, tt.value)
			}
		})
	}
}

// A pattern that is not inverted still matches a part of the value. This test
// records the limit, it does not ask for it.
func TestConvertString_NormalPatternIsNotAnchored(t *testing.T) {
	if _, err := ConvertString("xabcx", stringType(&SchemaPattern{Pattern: "abc"})); err != nil {
		t.Errorf("unexpected error: %v", err)
	}
}

// In an XSD expression "^" and "$" are normal characters. So the pattern of
// the cluster-id of BGP does not match 0.0.0.0, and the value is accepted.
func TestConvertString_InvertedPatternWithLiteralAnchors(t *testing.T) {
	lst := stringType(&SchemaPattern{Pattern: clusterIDZeroPattern, Inverted: true})
	if _, err := ConvertString("0.0.0.0", lst); err != nil {
		t.Errorf("unexpected error: %v", err)
	}
}
