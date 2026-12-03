package server

import (
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/social"
)

// Social feed: topics, channel and student posts, reactions, threaded comments, reports and the reaction
// experiment (FEATURE_SOCIAL_FEED, off by default; docs/SOCIAL.md, docs/api/social.md). Importing the package also
// registers the bridge from the opportunity pipeline (feeds.OnChange) and its daily catch-up.
func init() { register(func(mux httpx.Router) { social.Routes(mux) }) }
