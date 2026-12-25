package server

import (
	"fmt"
	"net/http"

	"github.com/hurried9326/mcui/internal/master/model"
	"github.com/hurried9326/mcui/pkg/proto"
)

func (s *Server) handleRemotePreview(w http.ResponseWriter, r *http.Request, _ *model.User) {
	id, ok := parseUintParam(w, r, "id")
	if !ok {
		return
	}
	var input struct{ Name, URL string }
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	if r.ContentLength != 0 && !decodeCatalogBody(w, r, &input) {
		return
	}
	preview, err := s.subSvc.PreviewRemote(r.Context(), model.SubscriptionRemote{ID: id, Name: input.Name, URL: input.URL}, input.Name != "" || input.URL != "")
	writeCatalogResult(w, http.StatusOK, "remote", preview, err)
}

func (s *Server) handleRemoteHistory(w http.ResponseWriter, r *http.Request, _ *model.User) {
	id, ok := parseUintParam(w, r, "id")
	if !ok {
		return
	}
	rows, err := s.subSvc.RemoteHistory(r.Context(), id)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, proto.APIEnvelope[any]{Msg: "cannot load remote history"})
		return
	}
	writeJSON(w, http.StatusOK, proto.APIEnvelope[any]{Success: true, Obj: rows})
}

func (s *Server) remoteChange(action string) adminHandler {
	return func(w http.ResponseWriter, r *http.Request, user *model.User) {
		id, ok := parseUintParam(w, r, "id")
		if !ok {
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 4096)
		var err error
		switch action {
		case "apply":
			var in struct {
				Token      string
				AcceptDrop bool
			}
			if !decodeCatalogBody(w, r, &in) {
				return
			}
			err = s.subSvc.ApplyRemote(r.Context(), id, in.Token, in.AcceptDrop)
		case "schedule":
			var in struct {
				RefreshMinutes *int
				NotifyFailures bool
			}
			if !decodeCatalogBody(w, r, &in) {
				return
			}
			if in.RefreshMinutes == nil {
				writeJSON(w, http.StatusBadRequest, proto.APIEnvelope[any]{Msg: "refreshMinutes is required"})
				return
			}
			err = s.subSvc.ScheduleRemote(r.Context(), id, *in.RefreshMinutes, in.NotifyFailures)
		case "restore":
			var in struct {
				SnapshotID uint
				UpdatedAt  int64
			}
			if !decodeCatalogBody(w, r, &in) {
				return
			}
			err = s.subSvc.RestoreRemote(r.Context(), id, in.SnapshotID, in.UpdatedAt)
		default:
			http.NotFound(w, r)
			return
		}
		s.auditSvc.Record(user.Username, s.clientIP(r), "subscription_remote."+action, fmt.Sprintf("remote#%d", id), "", err == nil)
		writeCatalogResult(w, http.StatusOK, "remote", nil, err)
	}
}
