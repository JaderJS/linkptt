package application

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/JaderJS/linkptt/pkg/protocol"
)

type fakeFloorLeaseController struct {
	renew func(
		ctx context.Context,
		roomID string,
		leaseID string,
	) (FloorRenewalResult, error)

	release func(
		ctx context.Context,
		roomID string,
		leaseID string,
	) (FloorReleaseResult, error)
}

func (f *fakeFloorLeaseController) RenewFloor(
	ctx context.Context,
	roomID string,
	leaseID string,
) (FloorRenewalResult, error) {
	return f.renew(ctx, roomID, leaseID)
}

func (f *fakeFloorLeaseController) ReleaseFloor(
	ctx context.Context,
	roomID string,
	leaseID string,
) (FloorReleaseResult, error) {
	return f.release(ctx, roomID, leaseID)
}

func testGrant(expiry time.Time) protocol.PTTGranted {
	return protocol.PTTGranted{
		RoomID:    "room-1",
		LeaseID:   "lease-1",
		ExpiresAt: expiry,
	}
}

func TestFloorLeaseKeeperRenewsAutomatically(t *testing.T) {
	renewed := make(chan struct{}, 1)

	session := &fakeFloorLeaseController{
		renew: func(
			ctx context.Context,
			roomID string,
			leaseID string,
		) (FloorRenewalResult, error) {
			renewed <- struct{}{}

			return FloorRenewalResult{
				Renewed: &protocol.PTTRenewed{
					RoomID:    roomID,
					LeaseID:   leaseID,
					ExpiresAt: time.Now().Add(time.Second),
				},
			}, nil
		},
		release: func(
			ctx context.Context,
			roomID string,
			leaseID string,
		) (FloorReleaseResult, error) {
			return FloorReleaseResult{
				Released: &protocol.PTTReleased{
					RoomID:  roomID,
					LeaseID: leaseID,
				},
			}, nil
		},
	}

	keeper, err := NewFloorLeaseKeeper(
		context.Background(),
		session,
		testGrant(time.Now().Add(200*time.Millisecond)),
	)
	if err != nil {
		t.Fatal(err)
	}

	select {
	case <-renewed:
	case <-time.After(time.Second):
		t.Fatal("automatic renewal did not happen")
	}

	ctx, cancel := context.WithTimeout(
		context.Background(),
		time.Second,
	)
	defer cancel()

	result, err := keeper.Release(ctx)
	if err != nil {
		t.Fatalf("release lease: %v", err)
	}

	if result.Released == nil {
		t.Fatal("expected released response")
	}
}

func TestFloorLeaseKeeperStopsWhenExpired(t *testing.T) {
	session := &fakeFloorLeaseController{
		renew: func(
			ctx context.Context,
			roomID string,
			leaseID string,
		) (FloorRenewalResult, error) {
			return FloorRenewalResult{
				Expired: &protocol.PTTExpired{
					RoomID:  roomID,
					LeaseID: leaseID,
				},
			}, nil
		},
		release: func(
			ctx context.Context,
			roomID string,
			leaseID string,
		) (FloorReleaseResult, error) {
			return FloorReleaseResult{
				Expired: &protocol.PTTExpired{
					RoomID:  roomID,
					LeaseID: leaseID,
				},
			}, nil
		},
	}

	keeper, err := NewFloorLeaseKeeper(
		context.Background(),
		session,
		testGrant(time.Now().Add(200*time.Millisecond)),
	)
	if err != nil {
		t.Fatal(err)
	}

	select {
	case <-keeper.Done():
	case <-time.After(time.Second):
		t.Fatal("lease keeper did not stop")
	}

	if !errors.Is(keeper.Err(), ErrPTTLeaseExpired) {
		t.Fatalf("unexpected error: %v", keeper.Err())
	}
}

func TestFloorLeaseKeeperStopsOnRenewalError(t *testing.T) {
	expectedErr := errors.New("connection lost")

	session := &fakeFloorLeaseController{
		renew: func(
			ctx context.Context,
			roomID string,
			leaseID string,
		) (FloorRenewalResult, error) {
			return FloorRenewalResult{}, expectedErr
		},
		release: func(
			ctx context.Context,
			roomID string,
			leaseID string,
		) (FloorReleaseResult, error) {
			return FloorReleaseResult{}, nil
		},
	}

	keeper, err := NewFloorLeaseKeeper(
		context.Background(),
		session,
		testGrant(time.Now().Add(200*time.Millisecond)),
	)
	if err != nil {
		t.Fatal(err)
	}

	select {
	case <-keeper.Done():
	case <-time.After(time.Second):
		t.Fatal("lease keeper did not stop")
	}

	if !errors.Is(keeper.Err(), expectedErr) {
		t.Fatalf("got %v, want %v", keeper.Err(), expectedErr)
	}
}

func TestFloorLeaseKeeperReleaseStopsRenewal(t *testing.T) {
	var renewCalls atomic.Int32

	session := &fakeFloorLeaseController{
		renew: func(
			ctx context.Context,
			roomID string,
			leaseID string,
		) (FloorRenewalResult, error) {
			renewCalls.Add(1)
			return FloorRenewalResult{}, nil
		},
		release: func(
			ctx context.Context,
			roomID string,
			leaseID string,
		) (FloorReleaseResult, error) {
			return FloorReleaseResult{
				Released: &protocol.PTTReleased{
					RoomID:  roomID,
					LeaseID: leaseID,
				},
			}, nil
		},
	}

	keeper, err := NewFloorLeaseKeeper(
		context.Background(),
		session,
		testGrant(time.Now().Add(10*time.Second)),
	)
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(
		context.Background(),
		time.Second,
	)
	defer cancel()

	_, err = keeper.Release(ctx)
	if err != nil {
		t.Fatal(err)
	}

	if renewCalls.Load() != 0 {
		t.Fatalf("unexpected renewal calls: %d", renewCalls.Load())
	}
}
