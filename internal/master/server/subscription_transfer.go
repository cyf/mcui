package server

import (
	"net/http"

	"github.com/hurried9326/mcui/internal/master/model"
	"github.com/hurried9326/mcui/internal/master/sub"
	"github.com/hurried9326/mcui/pkg/proto"
)

// Import is a validation-only operation. Never accept profile bindings, source
// credentials or a destination ID. Existing create/save endpoints commit edits.
func (s *Server) handlePreviewTransfer(w http.ResponseWriter, r *http.Request, _ *model.User) {
	var file struct {
		Version  int                         `json:"version"`
		Kind     string                      `json:"kind"`
		Template *model.SubscriptionTemplate `json:"template,omitempty"`
		Options  *model.SubscriptionOptions  `json:"options,omitempty"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 256<<10)
	if !decodeCatalogBody(w, r, &file) {
		return
	}
	var err error
	switch {
	case file.Version == 1 && file.Kind == "mcui-template" && file.Template != nil && file.Template.ID == 0 && file.Options == nil:
		if file.Template.TestURL == "" {
			file.Template.TestURL = sub.DefaultSubscriptionTemplate(file.Template.Format).TestURL
		}
		_, err = sub.PreviewTemplate(*file.Template)
	case file.Version == 1 && file.Kind == "mcui-options" && file.Options != nil && file.Template == nil:
		err = sub.ValidateOptions(*file.Options)
	default:
		writeJSON(w, http.StatusBadRequest, proto.APIEnvelope[any]{Msg: "unsupported MCUI subscription file"})
		return
	}
	writeCatalogResult(w, http.StatusOK, "transfer", file, err)
}
