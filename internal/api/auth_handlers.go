package api

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/hostdeck/hostdeck/internal/apperr"
	"github.com/hostdeck/hostdeck/internal/auth"
	"github.com/hostdeck/hostdeck/internal/db"
)

type userResp struct {
	User *db.User `json:"user"`
}

func (a *API) setupStatus(w http.ResponseWriter, r *http.Request) {
	need, err := a.Auth.NeedsSetup(r.Context())
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"needsSetup": need})
}

type credentials struct {
	Username string `json:"username"`
	Password string `json:"password"`
	TOTP     string `json:"totp"`
}

func (a *API) setup(w http.ResponseWriter, r *http.Request) {
	var in credentials
	if err := decode(w, r, &in); err != nil {
		a.fail(w, r, err)
		return
	}
	u, tok, err := a.Auth.Setup(r.Context(), in.Username, in.Password, meta(r))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	setSessionCookie(w, r, tok)
	writeJSON(w, http.StatusOK, userResp{u})
}

func (a *API) login(w http.ResponseWriter, r *http.Request) {
	var in credentials
	if err := decode(w, r, &in); err != nil {
		a.fail(w, r, err)
		return
	}
	if need, _ := a.Auth.NeedsSetup(r.Context()); need {
		writeErr(w, apperr.New(http.StatusUnauthorized, apperr.CodeSetupRequired, "HostDeck needs to be set up"))
		return
	}
	u, tok, err := a.Auth.Login(r.Context(), in.Username, in.Password, in.TOTP, meta(r))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	setSessionCookie(w, r, tok)
	writeJSON(w, http.StatusOK, userResp{u})
}

func (a *API) logout(w http.ResponseWriter, r *http.Request) {
	if err := a.Auth.Logout(r.Context(), sessionFrom(r)); err != nil && err != db.ErrNotFound {
		a.fail(w, r, err)
		return
	}
	a.audit_(r, "logout", userFrom(r).Username)
	clearSessionCookie(w, r)
	noContent(w)
}

func (a *API) me(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, userResp{userFrom(r)})
}

func (a *API) listSessions(w http.ResponseWriter, r *http.Request) {
	list, err := a.Auth.ListSessions(r.Context(), userFrom(r).ID, sessionFrom(r).ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (a *API) revokeSession(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := a.Auth.RevokeSession(r.Context(), userFrom(r).ID, id); err != nil {
		if err == db.ErrNotFound {
			a.fail(w, r, apperr.NotFound("session not found"))
			return
		}
		a.fail(w, r, err)
		return
	}
	a.audit_(r, "session.revoke", id)
	if id == sessionFrom(r).ID {
		clearSessionCookie(w, r)
	}
	noContent(w)
}

func (a *API) revokeOtherSessions(w http.ResponseWriter, r *http.Request) {
	if err := a.Auth.RevokeOthers(r.Context(), userFrom(r).ID, sessionFrom(r).ID); err != nil {
		a.fail(w, r, err)
		return
	}
	a.audit_(r, "session.revoke_others", userFrom(r).Username)
	noContent(w)
}

func (a *API) changePassword(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Current string `json:"current"`
		Next    string `json:"next"`
	}
	if err := decode(w, r, &in); err != nil {
		a.fail(w, r, err)
		return
	}
	if err := a.Auth.ChangePassword(r.Context(), userFrom(r), sessionFrom(r).ID, in.Current, in.Next); err != nil {
		a.fail(w, r, err)
		return
	}
	a.audit_(r, "password.change", userFrom(r).Username)
	noContent(w)
}

func (a *API) totpSetup(w http.ResponseWriter, r *http.Request) {
	secret, url, err := a.Auth.TOTPSetup(r.Context(), userFrom(r))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"secret": secret, "otpauthUrl": url})
}

type codeBody struct {
	Code string `json:"code"`
}

func (a *API) totpEnable(w http.ResponseWriter, r *http.Request) {
	var in codeBody
	if err := decode(w, r, &in); err != nil {
		a.fail(w, r, err)
		return
	}
	codes, err := a.Auth.TOTPEnable(r.Context(), userFrom(r), in.Code)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.audit_(r, "totp.enable", userFrom(r).Username)
	writeJSON(w, http.StatusOK, map[string][]string{"recoveryCodes": codes})
}

func (a *API) totpDisable(w http.ResponseWriter, r *http.Request) {
	var in codeBody
	if err := decode(w, r, &in); err != nil {
		a.fail(w, r, err)
		return
	}
	if err := a.Auth.TOTPDisable(r.Context(), userFrom(r), in.Code); err != nil {
		a.fail(w, r, err)
		return
	}
	a.audit_(r, "totp.disable", userFrom(r).Username)
	noContent(w)
}

// ---- users ----

func (a *API) listUsers(w http.ResponseWriter, r *http.Request) {
	list, err := a.DB.ListUsers(r.Context())
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (a *API) createUser(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Username string `json:"username"`
		Password string `json:"password"`
		Role     string `json:"role"`
	}
	if err := decode(w, r, &in); err != nil {
		a.fail(w, r, err)
		return
	}
	if in.Role == "" {
		in.Role = auth.RoleUser
	}
	if in.Role == auth.RoleOwner {
		a.fail(w, r, apperr.Validation("there can only be one owner"))
		return
	}
	u, err := a.Auth.CreateUser(r.Context(), in.Username, in.Password, in.Role)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.audit_(r, "user.create", u.Username)
	writeJSON(w, http.StatusOK, u)
}

func (a *API) updateUser(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Role     *string `json:"role"`
		Password *string `json:"password"`
	}
	if err := decode(w, r, &in); err != nil {
		a.fail(w, r, err)
		return
	}
	me := userFrom(r)
	target, err := a.DB.GetUser(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		a.fail(w, r, apperr.NotFound("user not found"))
		return
	}
	if target.Role == auth.RoleOwner && me.ID != target.ID {
		a.fail(w, r, apperr.Forbidden("only the owner can change the owner account"))
		return
	}
	if in.Role != nil && *in.Role != target.Role {
		switch {
		case target.Role == auth.RoleOwner:
			a.fail(w, r, apperr.Validation("the owner's role cannot be changed"))
			return
		case *in.Role == auth.RoleOwner:
			a.fail(w, r, apperr.Validation("there can only be one owner"))
			return
		case !auth.ValidRole(*in.Role):
			a.fail(w, r, apperr.Validation("invalid role"))
			return
		}
		target.Role = *in.Role
		if err := a.DB.UpdateUser(r.Context(), target); err != nil {
			a.fail(w, r, err)
			return
		}
		a.audit_(r, "user.role", target.Username+" -> "+target.Role)
	}
	if in.Password != nil {
		if err := a.Auth.SetPassword(r.Context(), target, *in.Password); err != nil {
			a.fail(w, r, err)
			return
		}
		keep := ""
		if target.ID == me.ID {
			keep = sessionFrom(r).ID
		}
		_ = a.Auth.RevokeOthers(r.Context(), target.ID, keep)
		a.audit_(r, "user.password", target.Username)
	}
	writeJSON(w, http.StatusOK, target)
}

func (a *API) deleteUser(w http.ResponseWriter, r *http.Request) {
	me := userFrom(r)
	target, err := a.DB.GetUser(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		a.fail(w, r, apperr.NotFound("user not found"))
		return
	}
	if target.ID == me.ID {
		a.fail(w, r, apperr.Validation("you cannot delete your own account"))
		return
	}
	if target.Role == auth.RoleOwner {
		a.fail(w, r, apperr.Forbidden("the owner account cannot be deleted"))
		return
	}
	if err := a.DB.DeleteUser(r.Context(), target.ID); err != nil {
		a.fail(w, r, err)
		return
	}
	a.audit_(r, "user.delete", target.Username)
	noContent(w)
}
