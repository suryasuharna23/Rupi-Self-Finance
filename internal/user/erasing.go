package user

import "context"

// ErasingStore is a Store that erases the user's data held elsewhere before it
// marks the account deleted. Services running in one process (cmd/rupi) use it;
// when they run separately, the User Service does the same in DeleteUser.
type ErasingStore struct {
	*Store
	erase Eraser
}

func NewErasingStore(s *Store, erase Eraser) *ErasingStore {
	return &ErasingStore{Store: s, erase: erase}
}

// Delete erases first. If that fails the account stays, so the user can try again.
func (s *ErasingStore) Delete(ctx context.Context, userID string) error {
	if err := s.erase.DeleteUserData(ctx, userID); err != nil {
		return err
	}
	return s.Store.Delete(ctx, userID)
}
