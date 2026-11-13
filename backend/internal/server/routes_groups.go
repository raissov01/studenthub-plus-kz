package server

import (
	"github.com/raissov01/studenthub-plus-kz/backend/internal/groups"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
)

// Study groups and the group timetable: /api/groups/*, behind the "groups" switch (docs/groups.md).
func init() { register(func(mux httpx.Router) { groups.Routes(mux) }) }
