package server

import (
	"fmt"
	"net/http"

	"github.com/hurried9326/mcui/internal/master/model"
	"github.com/hurried9326/mcui/internal/master/sub"
	"github.com/hurried9326/mcui/pkg/proto"
)

func (s *Server) handleListExternals(w http.ResponseWriter, r *http.Request, _ *model.User) {
	rows, err := s.subSvc.ListExternals(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, proto.APIEnvelope[any]{Msg: "cannot load external nodes"})
		return
	}
	writeJSON(w, http.StatusOK, proto.APIEnvelope[any]{Success: true, Obj: rows})
}

func (s *Server) handleSaveExternals(w http.ResponseWriter, r *http.Request, user *model.User) {
	var in sub.ExternalInput
	if !decodeCatalogBody(w, r, &in) {
		return
	}
	if r.Method == http.MethodPost {
		result, err := s.subSvc.ImportExternals(r.Context(), in)
		s.auditSvc.Record(user.Username, s.clientIP(r), "subscription_external.import", "externals",
			fmt.Sprintf("created=%d duplicates=%d", result.Created, result.Duplicates), err == nil)
		writeCatalogResult(w, http.StatusCreated, "external", result, err)
		return
	}
	id, ok := parseUintParam(w, r, "id")
	if !ok {
		return
	}
	err := s.subSvc.UpdateExternal(r.Context(), id, in)
	s.writeCatalogMutation(w, r, user, "external", id, nil, err)
}

func (s *Server) handleChangeExternals(w http.ResponseWriter, r *http.Request, user *model.User) {
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	var in struct {
		IDs    []uint `json:"ids"`
		Action string `json:"action"`
	}
	if !decodeCatalogBody(w, r, &in) {
		return
	}
	if in.Action != "enable" && in.Action != "disable" && in.Action != "delete" {
		writeJSON(w, http.StatusBadRequest, proto.APIEnvelope[any]{Msg: "invalid external node action"})
		return
	}
	err := s.subSvc.ChangeExternals(r.Context(), in.IDs, in.Action)
	s.auditSvc.Record(user.Username, s.clientIP(r), "subscription_external."+in.Action, "externals", fmt.Sprint(in.IDs), err == nil)
	writeCatalogResult(w, http.StatusOK, "external", nil, err)
}
