package application

import (
	"context"
	"strings"

	"github.com/JaderJS/linkptt/internal/server/domain"
)

const (
	defaultRecordingPageSize = 50
	maxRecordingPageSize     = 100
)

type ListRoomRecordingsCommand struct {
	RoomID string
	Limit  int
	Offset int
}

type ListRoomRecordingsResult struct {
	Recordings []*domain.TransmissionRecording
	Total      int64
	Limit      int
	Offset     int
}

type ListRoomRecordings struct {
	recordings TransmissionRecordingReader
}

func NewListRoomRecordings(
	recordings TransmissionRecordingReader,
) (*ListRoomRecordings, error) {
	if recordings == nil {
		return nil, ErrMissingDependency
	}

	return &ListRoomRecordings{
		recordings: recordings,
	}, nil
}

func (uc *ListRoomRecordings) Execute(
	ctx context.Context,
	command ListRoomRecordingsCommand,
) (ListRoomRecordingsResult, error) {
	if uc == nil {
		return ListRoomRecordingsResult{}, ErrMissingDependency
	}

	if ctx == nil {
		return ListRoomRecordingsResult{}, ErrInvalidContext
	}

	if err := ctx.Err(); err != nil {
		return ListRoomRecordingsResult{}, err
	}

	roomID := strings.TrimSpace(command.RoomID)

	if roomID == "" {
		return ListRoomRecordingsResult{}, ErrInvalidCommand
	}

	limit := command.Limit
	if limit == 0 {
		limit = defaultRecordingPageSize
	}

	if limit < 1 || limit > maxRecordingPageSize {
		return ListRoomRecordingsResult{}, ErrInvalidCommand
	}

	offset := command.Offset
	if offset < 0 {
		return ListRoomRecordingsResult{}, ErrInvalidCommand
	}

	records, total, err := uc.recordings.ListByRoom(
		ctx,
		roomID,
		limit,
		offset,
	)
	if err != nil {
		return ListRoomRecordingsResult{}, err
	}

	if records == nil {
		records = make(
			[]*domain.TransmissionRecording,
			0,
		)
	}

	return ListRoomRecordingsResult{
		Recordings: records,
		Total:      total,
		Limit:      limit,
		Offset:     offset,
	}, nil
}
