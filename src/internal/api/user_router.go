package api

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/ADHFMZ7/crypto-exchange/internal/auth"
	"github.com/ADHFMZ7/crypto-exchange/internal/models"
	"github.com/ADHFMZ7/crypto-exchange/internal/services"
	"github.com/ADHFMZ7/crypto-exchange/internal/stores"
)

// TODO: Take in user service or all services? Make decision later
type UserRouter struct {
	Services *services.Services
}

func NewUserRouter(service *services.Services) *UserRouter {
	return &UserRouter{Services: service}
}

func (router *UserRouter) Register(mux *http.ServeMux) {

	mux.Handle(
		"OPTIONS /users/",
		http.HandlerFunc(emptyHandler),
	)
	// TODO: Move this endpoint to auth router
	mux.Handle(
		"POST /users",
		http.HandlerFunc(router.UserRegister),
	)
	mux.Handle(
		"GET /users/me",
		Authenticate(http.HandlerFunc(router.UserGetSelf)),
	)
}

// Handlers below here
func (router *UserRouter) UserRegister(w http.ResponseWriter, r *http.Request) {
	// POST /users/ - register new user
	// Request body JSON format:
	// {
	//   "email": "
	//   "fullname": "",
	//   "password": ""
	// }
	// Responses:
	// 201 Created - user successfully registered
	// 400 Bad Request - invalid request data
	// 409 Conflict - email already registered

	var userForm models.UserAuth
	if err := json.NewDecoder(r.Body).Decode(&userForm); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	ctx := r.Context()
	user, err := router.Services.Users.RegisterUser(
		ctx, userForm.Email, userForm.Fullname, userForm.Password)
	switch {
	case err == nil:
		writeJSON(w, http.StatusCreated, user)
	case errors.Is(err, services.ErrInvalidSignup):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, stores.ErrEmailTaken):
		writeError(w, http.StatusConflict, err.Error())
	default:
		writeError(w, http.StatusInternalServerError, "could not create account")
	}
}

func (router *UserRouter) UserGetSelf(w http.ResponseWriter, r *http.Request) {
	// GET /users/me - get info about the authenticated user
	// Responses:
	// 200 OK - user info returned
	// 401 Unauthorized - user not authenticated

	ctx := r.Context()
	userID, ok := auth.UserIDFromContext(ctx)
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	user, err := router.Services.Users.GetUserByID(ctx, userID)
	if err != nil {
		writeError(w, http.StatusNotFound, "user not found")
		return
	}

	writeJSON(w, http.StatusOK, user)
}
