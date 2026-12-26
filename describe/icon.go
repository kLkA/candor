package describe

import (
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
)

// Icon is a picture. A host draws it in the colour of its text, so it has one colour.
type Icon struct {
	MimeType string `json:"mimeType"`
	Text     string `json:"text"`
}

const (
	svgType  = "image/svg+xml"
	svgSpace = "http://www.w3.org/2000/svg"
	// maxIcon is the largest icon in bytes.
	maxIcon = 4 << 10
)

// SVG returns an icon from the text of an SVG file. The program embeds the file.
func SVG(text string) *Icon { return &Icon{MimeType: svgType, Text: strings.TrimSpace(text)} }

var (
	boxes    = []string{"0 0 16 16", "0 0 24 24"}
	elements = []string{"svg", "title", "g", "path", "circle", "ellipse", "rect", "line", "polyline", "polygon"}
	// attributes are the geometry and the settings of a line. The colours are checked on their own.
	attributes = []string{"d", "x", "y", "width", "height", "rx", "ry", "r", "cx", "cy", "x1", "y1", "x2", "y2", "points", "transform", "fill-rule",
		"stroke-width", "stroke-linecap", "stroke-linejoin", "stroke-miterlimit", "stroke-dasharray", "stroke-dashoffset", "role"}
)

// Check says what is wrong with an icon. The rules leave no way to run a script or to load something. A host uses the icon only when
// they hold, because it comes from another program.
func (i *Icon) Check() error {
	if i.MimeType != svgType {
		return fmt.Errorf("the type is %q and not %s", i.MimeType, svgType)
	}
	if len(i.Text) > maxIcon {
		return fmt.Errorf("it has %d bytes, and %d is the limit", len(i.Text), maxIcon)
	}
	d := xml.NewDecoder(strings.NewReader(i.Text))
	var open []string
	roots := 0
	for {
		t, err := d.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return fmt.Errorf("it is no SVG: %w", err)
		}
		switch t := t.(type) {
		case xml.StartElement:
			if len(open) == 0 {
				roots++
			}
			if err := element(t, len(open) == 0); err != nil {
				return err
			}
			open = append(open, t.Name.Local)
		case xml.EndElement:
			open = open[:len(open)-1]
		case xml.CharData:
			if strings.TrimSpace(string(t)) != "" && (len(open) == 0 || open[len(open)-1] != "title") {
				return errors.New("it has a text outside a title")
			}
		default:
			return errors.New("it has something else than elements, such as a comment or an instruction")
		}
	}
	if roots != 1 {
		return errors.New("it must have one element svg")
	}
	return nil
}

func element(t xml.StartElement, root bool) error {
	name := t.Name.Local
	if t.Name.Space != svgSpace || !slices.Contains(elements, name) || root != (name == "svg") {
		return fmt.Errorf("the element %q is not allowed here; the root is svg with xmlns=%q", name, svgSpace)
	}
	box := false
	for _, a := range t.Attr {
		n := a.Name.Local
		switch {
		case a.Name.Space != "":
			return fmt.Errorf("the attribute %s:%s is not allowed", a.Name.Space, n)
		case n == "xmlns" && root:
		case n == "viewBox" && root:
			if !slices.Contains(boxes, a.Value) {
				return fmt.Errorf("the view box is %q and not %s", a.Value, strings.Join(boxes, " or "))
			}
			box = true
		case n == "fill" || n == "stroke":
			if a.Value != "none" && a.Value != "currentColor" {
				return fmt.Errorf("the colour %q is not allowed; use none or currentColor", a.Value)
			}
		case !slices.Contains(attributes, n):
			return fmt.Errorf("the attribute %q is not allowed", n)
		case strings.Contains(strings.ToLower(a.Value), "url") || strings.ContainsAny(a.Value, ":&<>\\"):
			return fmt.Errorf("the value of %q is not allowed", n)
		}
	}
	if root && !box {
		return fmt.Errorf("the view box is missing; it is %s", strings.Join(boxes, " or "))
	}
	return nil
}
