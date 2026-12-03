package models

import "time"

// Role is what an account may do in the organization. A role covers every
// project of the organization.
//
//   - owner: everything, including deciding who else is an owner. The
//     account the setup form creates is the first owner, and the
//     organization always keeps at least one.
//   - admin: everything else that changes something: projects, their
//     settings, apps and keys, members (except owners), the server's
//     settings.
//   - member: reads every report of every project; changes nothing but
//     the event favorites.
type Role string

const (
	RoleOwner  Role = "owner"
	RoleAdmin  Role = "admin"
	RoleMember Role = "member"
)

// Valid reports whether r is one of the three roles.
func (r Role) Valid() bool {
	return r == RoleOwner || r == RoleAdmin || r == RoleMember
}

// Manage reports whether the role may change the organization's projects,
// settings and members, and the server's settings.
func (r Role) Manage() bool { return r == RoleOwner || r == RoleAdmin }

// Membership is one account's role in the organization. The pair
// (AccountId, OrgId) is unique.
type Membership struct {
	Id        string    `bson:"_id"` // sorted UUID (models.NewId)
	AccountId string    `bson:"account_id"`
	OrgId     string    `bson:"org_id"`
	Role      Role      `bson:"role"`
	CreatedAt time.Time `bson:"created_at"`
}
