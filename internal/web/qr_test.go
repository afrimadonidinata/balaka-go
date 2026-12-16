package web

import (
	"encoding/base64"
	"encoding/xml"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"strings"
	"testing"

	"github.com/makiuchi-d/gozxing"
	"github.com/makiuchi-d/gozxing/qrcode"
)

// Rasterize the actual SVG path rather than decoding a second copy of the
// encoder's matrix. Broken coordinates or missing modules affect this scan.
func TestEnrollmentQR(t *testing.T) {
	for _, secret := range []string{"JBSWY3DPEHPK3PXP", "ABCDEF"} {
		uri, err := enrollmentQR(secret, "budi")
		if err != nil {
			t.Fatal(err)
		}
		payload, ok := strings.CutPrefix(string(uri), "data:image/svg+xml;base64,")
		if !ok {
			t.Fatal("missing SVG data URI")
		}
		raw, err := base64.StdEncoding.DecodeString(payload)
		if err != nil {
			t.Fatal(err)
		}
		var svg struct {
			XMLName    xml.Name `xml:"http://www.w3.org/2000/svg svg"`
			ViewBox    string   `xml:"viewBox,attr"`
			Background struct {
				Fill string `xml:"fill,attr"`
			} `xml:"rect"`
			Path struct {
				Fill string `xml:"fill,attr"`
				D    string `xml:"d,attr"`
			} `xml:"path"`
		}
		if err := xml.Unmarshal(raw, &svg); err != nil {
			t.Fatal(err)
		}
		var w, h int
		if _, err := fmt.Sscanf(svg.ViewBox, "0 0 %d %d", &w, &h); err != nil || w != h || w < 21 || w > 185 || svg.Background.Fill != "white" || svg.Path.Fill != "#000" || !strings.HasPrefix(svg.Path.D, "M") {
			t.Fatal("invalid QR SVG")
		}
		const scale = 4
		img := image.NewGray(image.Rect(0, 0, w*scale, h*scale))
		draw.Draw(img, img.Bounds(), image.White, image.Point{}, draw.Src)
		for _, module := range strings.Split(svg.Path.D[1:], "M") {
			var x, y int
			if _, err := fmt.Sscanf(module, "%d %dh1v1h-1z", &x, &y); err != nil || x < 0 || y < 0 || x >= w || y >= h {
				t.Fatal("invalid QR module")
			}
			for dy := 0; dy < scale; dy++ {
				for dx := 0; dx < scale; dx++ {
					img.SetGray(x*scale+dx, y*scale+dy, color.Gray{})
				}
			}
		}
		bitmap, err := gozxing.NewBinaryBitmapFromImage(img)
		if err != nil {
			t.Fatal(err)
		}
		result, err := qrcode.NewQRCodeReader().Decode(bitmap, nil)
		if err != nil {
			t.Fatal(err)
		}
		if result.GetText() != "otpauth://totp/Balaka:budi?secret="+secret+"&issuer=Balaka&algorithm=SHA1&digits=6&period=30" {
			t.Fatal("incorrect authenticator URI")
		}
	}
}
