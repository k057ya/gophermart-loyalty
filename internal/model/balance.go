package model

import "encoding/json"

// Balance представляет доступные и списанные баллы в виде чисел JSON.
type Balance struct {
	Current   json.Number `json:"current"`
	Withdrawn json.Number `json:"withdrawn"`
}
