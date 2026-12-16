package api

// Storage map and deletion (STM-001..003). The helper enforces the guard
// rails; these handlers add the opt-ins, confirmation and audit.

import (
	"context"
	"net/http"
	"path/filepath"
	"time"

	"github.com/spud/spudshell/internal/helper"
	"github.com/spud/spudshell/internal/settings"
)

// storageTimeout is longer than the default: moving or purging a large tree
// means walking all of it.
const storageTimeout = 80 * time.Second

// storageHelper checks an opt-in and the helper, writing the refusal itself.
func (s *Server) storageHelper(w http.ResponseWriter, r *http.Request, optIn, action, target string) bool {
	if !s.Settings.Get(r.Context()).On(optIn) {
		msg := "The storage map is turned off for this device. Enable it in the device's settings first."
		if optIn == settings.DeleteFiles {
			msg = "Deleting files is turned off for this device. Enable it in the device's settings first."
		}
		if action != "" {
			s.auditReq(r, action, target, "refused", "not enabled")
		}
		writeError(w, 403, msg)
		return false
	}
	if s.Helper == nil || !s.Helper.Available() {
		if action != "" {
			s.auditReq(r, action, target, "failed", "helper unavailable")
		}
		writeError(w, 503, "The privileged helper is not running on this device.")
		return false
	}
	return true
}

func (s *Server) devStorageMap(w http.ResponseWriter, r *http.Request) {
	cfg := s.Settings.Get(r.Context())
	out := map[string]any{"enabled": cfg.On(settings.StorageMap), "deleteEnabled": cfg.On(settings.DeleteFiles)}
	if cfg.On(settings.StorageMap) {
		var v helper.StorageView
		switch {
		case s.Helper == nil || !s.Helper.Available():
			out["error"] = "The privileged helper is not running on this device."
		default:
			if err := s.Helper.Call(r.Context(), helper.OpStorageScan, helper.StorageScanParams{Action: "view", Path: r.URL.Query().Get("path")}, &v); err != nil {
				out["error"] = err.Error()
			} else {
				out["view"] = v
			}
		}
	}
	writeJSON(w, 200, out)
}

type storageScanReq struct {
	Path string `json:"path"`
}

func (s *Server) devStorageScan(w http.ResponseWriter, r *http.Request) {
	var req storageScanReq
	if err := decode(r, &req); err != nil {
		writeError(w, 400, err.Error())
		return
	}
	if !s.storageHelper(w, r, settings.StorageMap, "storage.scan", req.Path) {
		return
	}
	var v helper.StorageView
	if err := s.Helper.Call(r.Context(), helper.OpStorageScan, helper.StorageScanParams{Action: "start", Path: req.Path}, &v); err != nil {
		s.auditReq(r, "storage.scan", req.Path, "failed", err.Error())
		writeError(w, 502, "The helper refused: "+err.Error())
		return
	}
	s.auditReq(r, "storage.scan", req.Path, "ok", "")
	writeJSON(w, 200, v)
}

func (s *Server) devStorageTrashList(w http.ResponseWriter, r *http.Request) {
	if !s.storageHelper(w, r, settings.DeleteFiles, "", "") {
		return
	}
	items := []helper.TrashItem{}
	if err := s.Helper.Call(r.Context(), helper.OpStorageList, nil, &items); err != nil {
		writeError(w, 502, "The helper refused: "+err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"items": items})
}

type trashReq struct {
	Path     string `json:"path"`
	ItemID   string `json:"itemId"`
	Confirm  string `json:"confirm"` // the item's name, retyped
	DeviceID string `json:"deviceId"`
}

type trashActReq struct {
	Root     string `json:"root"`
	ID       string `json:"id"`
	Confirm  string `json:"confirm"` // the item's name, retyped; purge only
	DeviceID string `json:"deviceId"`
}

func (s *Server) devTrash(w http.ResponseWriter, r *http.Request) {
	var req trashReq
	if err := decode(r, &req); err != nil {
		writeError(w, 400, err.Error())
		return
	}
	const action = "action.trash"
	if !s.storageHelper(w, r, settings.DeleteFiles, action, req.Path) {
		return
	}
	if req.DeviceID != s.Self.ID || req.Confirm != filepath.Base(req.Path) {
		s.auditReq(r, action, req.Path, "refused", "confirmation did not match")
		writeError(w, 400, "Type the name exactly to confirm.")
		return
	}
	s.storageCall(w, r, action, req.Path, helper.OpStorageTrash, helper.StorageTrashParams{Path: req.Path, ItemID: req.ItemID})
}

func (s *Server) devTrashRestore(w http.ResponseWriter, r *http.Request) {
	s.devTrashAct(w, r, "action.trash_restore", helper.OpStorageRestore)
}

func (s *Server) devTrashPurge(w http.ResponseWriter, r *http.Request) {
	s.devTrashAct(w, r, "action.trash_purge", helper.OpStoragePurge)
}

func (s *Server) devTrashAct(w http.ResponseWriter, r *http.Request, action, op string) {
	var req trashActReq
	if err := decode(r, &req); err != nil {
		writeError(w, 400, err.Error())
		return
	}
	if !s.storageHelper(w, r, settings.DeleteFiles, action, req.ID) {
		return
	}
	if req.DeviceID != s.Self.ID {
		s.auditReq(r, action, req.ID, "refused", "confirmation did not match")
		writeError(w, 400, "The confirmation was for a different device.")
		return
	}
	// The name to retype comes from the trash itself, not from the request.
	var items []helper.TrashItem
	if err := s.Helper.Call(r.Context(), helper.OpStorageList, nil, &items); err != nil {
		writeError(w, 502, "The helper refused: "+err.Error())
		return
	}
	var item *helper.TrashItem
	for i := range items {
		if items[i].ID == req.ID && items[i].Root == req.Root {
			item = &items[i]
		}
	}
	if item == nil {
		writeError(w, 404, "That item is no longer in the trash.")
		return
	}
	if op == helper.OpStoragePurge && req.Confirm != item.Name {
		s.auditReq(r, action, item.Path, "refused", "confirmation did not match")
		writeError(w, 400, "Type the name exactly to confirm.")
		return
	}
	s.storageCall(w, r, action, item.Path, op, helper.StorageItemParams{Root: req.Root, ID: req.ID})
}

// storageCall runs one change and audits it. It outlives the browser request,
// so a closed tab does not lose the audit entry.
func (s *Server) storageCall(w http.ResponseWriter, r *http.Request, action, target, op string, params any) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), storageTimeout)
	defer cancel()
	var res helper.StorageResult
	if err := s.Helper.Call(ctx, op, params, &res); err != nil {
		s.auditReq(r, action, target, "failed", err.Error())
		writeError(w, 502, "The helper refused: "+err.Error())
		return
	}
	detail := ""
	if res.DryRun {
		detail = "helper dry-run: nothing changed"
	}
	s.auditReq(r, action, target, "ok", detail)
	writeJSON(w, 200, res)
}
