package notify

import "context"

// Attempts that run at the same time (S1-OUT-1). A receiver that never answers holds its slot for the whole
// timeout, so one workspace gets only a part of the workspaces' slots, and the hub's channels have their own.
const (
	hubParallel        = 4
	workspacesParallel = 8
	workspaceParallel  = 2
)

// workspaceSlots are the slots of one workspace; it exists while a send holds or waits for one.
type workspaceSlots struct {
	slots chan struct{}
	users int // protected by Sender.mu
}

func take(ctx context.Context, slots chan struct{}) (release func(), err error) {
	select {
	case slots <- struct{}{}:
		return func() { <-slots }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// slot waits for a send slot of the channel's scope, nil for the hub. A workspace takes one of its own first, so
// at most that many of its sends wait in the shared line.
func (s *Sender) slot(ctx context.Context, workspaceID *string) (release func(), err error) {
	if workspaceID == nil {
		return take(ctx, s.hubSlots)
	}
	s.mu.Lock()
	own := s.workspaces[*workspaceID]
	if own == nil {
		own = &workspaceSlots{slots: make(chan struct{}, workspaceParallel)}
		s.workspaces[*workspaceID] = own
	}
	own.users++
	s.mu.Unlock()
	leave := func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if own.users--; own.users == 0 {
			delete(s.workspaces, *workspaceID)
		}
	}
	releaseOwn, err := take(ctx, own.slots)
	if err != nil {
		leave()
		return nil, err
	}
	releaseShared, err := take(ctx, s.slots)
	if err != nil {
		releaseOwn()
		leave()
		return nil, err
	}
	return func() {
		releaseShared()
		releaseOwn()
		leave()
	}, nil
}
