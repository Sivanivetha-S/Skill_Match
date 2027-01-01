// Package models holds plain data types shared between packages.
package models

import "time"

// User is the public view of an account.
//
// It deliberately has no password field: the bcrypt hash is only ever handled
// inside the auth package, so it cannot leak through a JSON response by mistake.
type User struct {
	ID        int64     `json:"id"`
	Email     string    `json:"email"`
	FullName  string    `json:"full_name"`
	CreatedAt time.Time `json:"created_at"`
}
