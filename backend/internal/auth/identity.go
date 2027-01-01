package auth

import "context"

// Identity says who is making a request. It is filled in by the auth middleware.
// At most one of the two fields is set. Both empty means an anonymous visitor.
type Identity struct {
	UserID         int64  // registered user, from a verified JWT
	GuestTokenHash string // guest, from the hash of the X-Guest-Token header
}

// IsUser reports whether the request came from a logged-in user.
func (i Identity) IsUser() bool { return i.UserID != 0 }

// IsGuest reports whether the request carries a guest token.
func (i Identity) IsGuest() bool { return i.GuestTokenHash != "" }

// IsAnonymous reports whether there is no identity at all.
func (i Identity) IsAnonymous() bool { return !i.IsUser() && !i.IsGuest() }

type identityKey struct{}

// WithIdentity returns a context carrying id.
func WithIdentity(ctx context.Context, id Identity) context.Context {
	return context.WithValue(ctx, identityKey{}, id)
}

// FromContext returns the identity set by the auth middleware.
// If none was set, it returns an anonymous Identity.
func FromContext(ctx context.Context) Identity {
	id, _ := ctx.Value(identityKey{}).(Identity)
	return id
}
