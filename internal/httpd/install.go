package httpd

// Installing the deck as an app, spec 96: a manifest, and a page that links it.
// Only Android over an encrypted connection gets them. An iPhone would open the
// manifest's start address and lose the credential of the saved icon.

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"

	"deck/internal/brand"
)

// ManifestPath is where the manifest is.
const ManifestPath = "/manifest.webmanifest"

type manifestIcon struct {
	Src     string `json:"src"`
	Sizes   string `json:"sizes"`
	Type    string `json:"type"`
	Purpose string `json:"purpose"`
}

type manifest struct {
	ID         string         `json:"id"`
	Name       string         `json:"name"`
	ShortName  string         `json:"short_name"`
	StartURL   string         `json:"start_url"`
	Scope      string         `json:"scope"`
	Display    string         `json:"display"`
	Theme      string         `json:"theme_color"`
	Background string         `json:"background_color"`
	Icons      []manifestIcon `json:"icons"`
}

// Manifest describes the deck to a browser that installs it. It is the same for
// everyone and holds nothing of this computer.
func Manifest() []byte {
	icon := func(size, purpose string) manifestIcon {
		return manifestIcon{"/s/extra/icon-" + size + ".png", size + "x" + size, "image/png", purpose}
	}
	data, err := json.Marshal(manifest{
		ID: "/", Name: brand.Name, ShortName: brand.Name, StartURL: "/", Scope: "/",
		Display: "standalone", Theme: "#000000", Background: "#000000",
		Icons: []manifestIcon{icon("192", "any"), icon("512", "any"), icon("512", "maskable")},
	})
	if err != nil {
		panic(err) // only strings
	}
	return data
}

// Installable returns the phone's page with the link to the manifest.
func Installable(page []byte) []byte {
	return bytes.Replace(page, []byte("</head>"),
		[]byte(`<link rel="manifest" href="`+ManifestPath+`">`+"\n</head>"), 1)
}

// installFiles are the manifest and the page that links it, by URL path.
func installFiles(page *asset) static {
	s := static{ManifestPath: newAsset(Manifest(), "application/manifest+json", true)}
	if page != nil {
		s["/"] = newAsset(Installable(page.data), page.kind, true)
	}
	return s
}

// OffersInstall reports whether the page for r links the manifest. secret says
// that r came over an encrypted connection.
func OffersInstall(r *http.Request, secret bool) bool {
	return secret && strings.Contains(r.UserAgent(), "Android")
}
