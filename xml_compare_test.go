package vast

import (
	"encoding/xml"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

// xmlNode is a generic XML element. It lets the tests compare two documents
// without going through the VAST structs.
type xmlNode struct {
	XMLName  xml.Name
	Attrs    []xml.Attr `xml:",any,attr"`
	Children []xmlNode  `xml:",any"`
	Text     string     `xml:",chardata"`
	Raw      string     `xml:",innerxml"`
}

// assertXMLEquivalent asserts that both documents have the same elements in the
// same order, with the same attributes and text. See compareXML.
func assertXMLEquivalent(t *testing.T, expected, actual []byte) {
	t.Helper()
	assert.NoError(t, compareXML(expected, actual))
}

// compareXML returns an error describing the first difference between two
// documents. Attribute order, namespace prefixes and whitespace around elements
// and text are ignored. Element order is not: the VAST schemas define sequences.
func compareXML(expected, actual []byte) error {
	var want, got xmlNode
	if err := xml.Unmarshal(expected, &want); err != nil {
		return fmt.Errorf("parse expected XML: %w", err)
	}
	if err := xml.Unmarshal(actual, &got); err != nil {
		return fmt.Errorf("parse actual XML: %w", err)
	}
	if want.XMLName != got.XMLName {
		return fmt.Errorf("root element: want %s, got %s", formatXMLName(want.XMLName), formatXMLName(got.XMLName))
	}
	return compareXMLNodes(want, got, "/"+want.XMLName.Local)
}

// compareXMLNodes compares two elements that have the same name.
func compareXMLNodes(want, got xmlNode, path string) error {
	// Compared as lists rather than maps, so that a duplicated attribute is
	// reported as well.
	if w, g := want.sortedAttrs(), got.sortedAttrs(); !slices.Equal(w, g) {
		return fmt.Errorf("%s: attributes: want %v, got %v", path, w, g)
	}

	for i := range max(len(want.Children), len(got.Children)) {
		switch {
		case i >= len(got.Children):
			return fmt.Errorf("%s: missing child %d %s", path, i+1, formatXMLName(want.Children[i].XMLName))
		case i >= len(want.Children):
			return fmt.Errorf("%s: unexpected child %d %s", path, i+1, formatXMLName(got.Children[i].XMLName))
		case want.Children[i].XMLName != got.Children[i].XMLName:
			return fmt.Errorf("%s: child %d: want %s, got %s", path, i+1,
				formatXMLName(want.Children[i].XMLName), formatXMLName(got.Children[i].XMLName))
		}
	}

	// A leaf is compared by its raw content, because the decoded text is the same
	// for CDATA and for escaped text.
	w, g := want.Raw, got.Raw
	if len(want.Children) > 0 {
		w, g = want.Text, got.Text
	}
	if w, g = strings.TrimSpace(w), strings.TrimSpace(g); w != g {
		return fmt.Errorf("%s: content: want %q, got %q", path, w, g)
	}

	for i := range want.Children {
		// The index is the position among all children, starting at 1.
		childPath := fmt.Sprintf("%s/%s[%d]", path, want.Children[i].XMLName.Local, i+1)
		if err := compareXMLNodes(want.Children[i], got.Children[i], childPath); err != nil {
			return err
		}
	}
	return nil
}

// sortedAttrs returns the attributes in a stable order, without the namespace
// declarations: those are already resolved into the element and attribute names.
func (n xmlNode) sortedAttrs() []string {
	var attrs []string
	for _, attr := range n.Attrs {
		if attr.Name.Space == "xmlns" || attr.Name == (xml.Name{Local: "xmlns"}) {
			continue
		}
		attrs = append(attrs, fmt.Sprintf("%s=%q", formatXMLName(attr.Name), attr.Value))
	}
	slices.Sort(attrs)
	return attrs
}

func formatXMLName(name xml.Name) string {
	if name.Space == "" {
		return name.Local
	}
	return "{" + name.Space + "}" + name.Local
}

func TestCompareXML(t *testing.T) {
	equal := []struct{ name, expected, actual string }{
		{"identical", `<a x="1"><b>t</b></a>`, `<a x="1"><b>t</b></a>`},
		{"attribute order", `<a x="1" y="2"/>`, `<a y="2" x="1"/>`},
		{"whitespace", "<a>\n  <b> t </b>\n</a>", `<a><b>t</b></a>`},
		{"empty element form", `<a><b/></a>`, `<a><b></b></a>`},
		{"namespace prefix", `<a xmlns="urn:n"><b/></a>`, `<p:a xmlns:p="urn:n"><p:b/></p:a>`},
		{"attribute namespace prefix", `<a xmlns:p="urn:n" p:x="1"/>`, `<a xmlns:q="urn:n" q:x="1"/>`},
	}
	for _, tt := range equal {
		t.Run("equal/"+tt.name, func(t *testing.T) {
			assert.NoError(t, compareXML([]byte(tt.expected), []byte(tt.actual)))
		})
	}

	different := []struct{ name, expected, actual, err string }{
		{"root name", `<a/>`, `<b/>`, `root element: want a, got b`},
		{"root namespace", `<a xmlns="urn:n"/>`, `<a/>`, `root element: want {urn:n}a, got a`},
		{"child order", `<a><b/><c/></a>`, `<a><c/><b/></a>`, `/a: child 1: want b, got c`},
		{"order of same-named children", `<a><b>1</b><b>2</b></a>`, `<a><b>2</b><b>1</b></a>`, `/a/b[1]: content: want "1", got "2"`},
		{"missing child", `<a><b/><c/></a>`, `<a><b/></a>`, `/a: missing child 2 c`},
		{"unexpected child", `<a><b/></a>`, `<a><b/><c/></a>`, `/a: unexpected child 2 c`},
		{"missing attribute", `<a x="1"/>`, `<a/>`, `/a: attributes: want [x="1"], got []`},
		{"extra attribute", `<a/>`, `<a x="1"/>`, `/a: attributes: want [], got [x="1"]`},
		{"duplicated attribute", `<a x="1"/>`, `<a x="1" x="1"/>`, `/a: attributes: want [x="1"], got [x="1" x="1"]`},
		{"attribute value", `<a x="1"/>`, `<a x="2"/>`, `/a: attributes: want [x="1"], got [x="2"]`},
		{"attribute namespace", `<a xmlns:p="urn:n" p:x="1"/>`, `<a x="1"/>`, `/a: attributes: want [{urn:n}x="1"], got [x="1"]`},
		{"text", `<a><b>1</b></a>`, `<a><b>2</b></a>`, `/a/b[1]: content: want "1", got "2"`},
		{"CDATA became text", `<a><![CDATA[t]]></a>`, `<a>t</a>`, `/a: content: want "<![CDATA[t]]>", got "t"`},
		{"text next to children", `<a>t<b/></a>`, `<a><b/></a>`, `/a: content: want "t", got ""`},
		{"malformed expected", `<a>`, `<a/>`, `parse expected XML: XML syntax error on line 1: unexpected EOF`},
		{"malformed actual", `<a/>`, `<a>`, `parse actual XML: XML syntax error on line 1: unexpected EOF`},
	}
	for _, tt := range different {
		t.Run("different/"+tt.name, func(t *testing.T) {
			assert.EqualError(t, compareXML([]byte(tt.expected), []byte(tt.actual)), tt.err)
		})
	}
}
