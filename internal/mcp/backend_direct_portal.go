package mcp

import (
	"context"
	"errors"

	"openloc/internal/httputil"
	"openloc/internal/portal"
)

// PortalServices are what the portal tools need: the portal's service and
// the pipeline that translates a text without a project.
type PortalServices struct {
	Service    *portal.Service
	Translator portal.TextTranslator
}

// WirePortal gives the backend the portal's services.
func WirePortal(b Backend, svc PortalServices) {
	if d, ok := b.(*directBackend); ok {
		d.portal = svc
	}
}

func (b *directBackend) TranslateText(ctx context.Context, in TranslateTextIn) (portal.TextResult, error) {
	if b.portal.Service == nil || b.portal.Translator == nil {
		return portal.TextResult{}, invalidf("the translation portal is not available on this server")
	}
	tenantID, userID := scope(ctx)
	if ok, wait := b.portal.Service.TakeText(userID); !ok {
		return portal.TextResult{}, invalidf("too many translations; try again in %d seconds", int(wait.Seconds())+1)
	}
	res, err := b.portal.Service.TranslateText(ctx, b.portal.Translator, tenantID, userID, portal.TextInput{
		SetupID: in.SetupID, Source: in.Source, Targets: in.Targets, Text: in.Text,
	})
	var coded httputil.CodedError
	if errors.As(err, &coded) {
		// Portal not set up: worded for the user.
		return portal.TextResult{}, invalidf("%s", err.Error())
	}
	return res, serviceErr(err, "translate text")
}
