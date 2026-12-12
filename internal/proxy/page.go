package proxy

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"html/template"
	"net/http"

	"github.com/mtnaskari/gozar/internal/config"
	"github.com/mtnaskari/gozar/internal/samples"
)

//go:embed page.html
var pageHTML string

//go:embed page.js
var pageJS string

var (
	pageTmpl = template.Must(template.New("page").Parse(pageHTML))
	// The page allows only its own inline script and style, by hash.
	pageCSP = "default-src 'none'; style-src 'unsafe-inline'; img-src data:; script-src 'sha256-" + hashOf(pageJS) + "'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"
)

func hashOf(s string) string {
	sum := sha256.Sum256([]byte(s))
	return base64.StdEncoding.EncodeToString(sum[:])
}

type pageService struct {
	Name, Description, Upstream, Base, PathBase string
	Samples                                     []samples.Sample
}

type pageData struct {
	KeyName  string
	HeaderOK bool // reached with the header, so the URLs carry no key
	Services []pageService
	Script   template.JS
}

// servePage shows the base URL of every service, with code samples, for the key in use.
func servePage(w http.ResponseWriter, r *http.Request, rt *route) {
	cfg := rt.cfg
	data := pageData{KeyName: rt.keyName, HeaderOK: rt.pathKey == "", Script: template.JS(pageJS)} //nolint:gosec // a constant embedded at build time
	for i := range cfg.Services {
		svc := &cfg.Services[i]
		pathRT := *rt
		pathRT.subdomain = false
		ps := pageService{
			Name:     svc.Name,
			Upstream: svc.URL().String(),
			PathBase: publicBase(&pathRT, svc),
		}
		if k, ok := config.Catalog[svc.Name]; ok && svc.Upstream == "" {
			ps.Description = k.Description
		}
		ps.Base = ps.PathBase
		if cfg.Domain != "" {
			subRT := *rt
			subRT.subdomain = true
			if rt.host != cfg.Domain && !hostIs(rt.host, cfg.Domain) {
				// Reached by IP or another name: subdomains may not resolve, so lead with the path form.
				subRT.subdomain = false
			}
			ps.Base = publicBase(&subRT, svc)
		}
		ps.Samples = samples.For(svc.Kind(), ps.Base, svc.URL().String())
		data.Services = append(data.Services, ps)
	}
	var buf bytes.Buffer
	if err := pageTmpl.Execute(&buf, data); err != nil {
		http.Error(w, "page error", http.StatusInternalServerError)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Content-Security-Policy", pageCSP)
	h.Set("Cache-Control", "no-store")
	// The URL holds the key: don't send it to other sites.
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("X-Robots-Tag", "noindex, nofollow")
	h.Set("X-Content-Type-Options", "nosniff")
	if r.Method == http.MethodHead {
		return
	}
	_, _ = w.Write(buf.Bytes())
}

func hostIs(hostport, host string) bool {
	h := hostport
	for i := len(h) - 1; i >= 0; i-- {
		if h[i] == ':' {
			h = h[:i]
			break
		}
		if h[i] < '0' || h[i] > '9' {
			break
		}
	}
	return h == host
}
