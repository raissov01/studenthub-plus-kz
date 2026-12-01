package llm

import "net/http"

var defaultHTTP Doer = http.DefaultClient
