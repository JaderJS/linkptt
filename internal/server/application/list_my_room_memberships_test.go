package application

import (
	"context"
	"time"

	"github.com/JaderJS/linkptt/internal/server/domain"
)

type listMyRoomMembershipsRepositoryFake struct {
	memberships []domain.RoomMembership
	err         error

	userID string
	calls  int
}

func (f *listMyRoomMembershipsRepositoryFake) Create(
	context.Context,
	domain.RoomMembership,
) error {
	return nil
}

func (f *listMyRoomMembershipsRepositoryFake) FindByRoomUser(
	context.Context,
	string,
	string,
) (domain.RoomMembership, bool, error) {
	return domain.RoomMembership{}, false, nil
}

func (f *listMyRoomMembershipsRepositoryFake) ListActiveByUser(
	_ context.Context,
	userID string,
) ([]domain.RoomMembership, error) {
	f.calls++
	f.userID = userID

	return f.memberships, f.err
}

func (f *listMyRoomMembershipsRepositoryFake) Kick(
	context.Context,
	string,
	string,
	time.Time,
) error {
	return nil
}
