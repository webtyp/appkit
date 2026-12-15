package backend

import (
	"webtyp.com/auth"
	"webtyp.com/auth/authority"
	"webtyp.com/fmt"
)

// ErrNoAccountGiver: none of the app's sign-in modes can give an account (auth.GivesSignIn); a person saved in the
// staff screen could never sign in, so saving them is refused with this message instead of silently.
var ErrNoAccountGiver = fmt.Err("appkit: none of Backend.SignIn's modes gives sign-in accounts (auth.GivesSignIn)")

// lateAccounts is Deps.SignInAccounts: the modules are built before the sign-in (a mode finds the module it needs), so
// the mode that gives accounts is attached once it exists. Modules only call it from operations, after Build.
type lateAccounts struct {
	giver auth.GivesSignIn
	users *authority.Module // suspends and resumes any account, whichever mode gave it
}

func (l *lateAccounts) GiveSignIn(credential, name string) (string, error) {
	if l.giver == nil {
		return "", ErrNoAccountGiver
	}
	return l.giver.GiveSignIn(credential, name)
}

func (l *lateAccounts) SuspendSignIn(userID string) error {
	if l.users == nil {
		return ErrNoAccountGiver
	}
	return l.users.SuspendUser(userID)
}

func (l *lateAccounts) ResumeSignIn(userID string) error {
	if l.users == nil {
		return ErrNoAccountGiver
	}
	return l.users.ReactivateUser(userID)
}
