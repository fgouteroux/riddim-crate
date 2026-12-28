package gui

import (
	"errors"

	"riddim-crate/internal/about"
)

// openPage shows a page about the program in the usual browser. The window only
// names the page: it cannot open any address.
func (g *gui) openPage(req request) (any, error) {
	address := map[string]string{"site": about.Site, "site-fr": about.SiteFR, "guide": about.Guide, "guide-fr": about.GuideFR, "code": about.Code}[req.Kind]
	if address == "" {
		return nil, errors.New("this page does not exist")
	}
	return struct{}{}, g.browse(address)
}
