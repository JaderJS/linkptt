package application

import (
	"context"
	"strings"

	"github.com/JaderJS/linkptt/internal/server/domain"
)

type ArchiveRoomCommand struct {
	RoomID string
}

type ArchiveRoomResult struct {
	RoomID string
	Events []Event
}

type ArchiveRoom struct {
	rooms     RoomReader
	persister RoomArchivePersister
	clock     Clock
}

func NewArchiveRoom(
	rooms RoomReader,
	persister RoomArchivePersister,
	clock Clock,
) (*ArchiveRoom, error) {
	if rooms == nil || persister == nil || clock == nil {
		return nil, ErrMissingDependency
	}

	return &ArchiveRoom{
		rooms:     rooms,
		persister: persister,
		clock:     clock,
	}, nil
}

func (uc *ArchiveRoom) Execute(
	ctx context.Context,
	command ArchiveRoomCommand,
) (ArchiveRoomResult, error) {
	if uc == nil {
		return ArchiveRoomResult{}, ErrMissingDependency
	}

	roomID := strings.TrimSpace(command.RoomID)
	if roomID == "" {
		return ArchiveRoomResult{}, ErrInvalidCommand
	}

	room, err := findRoom(ctx, uc.rooms, roomID)
	if err != nil {
		return ArchiveRoomResult{}, err
	}

	if err := ctx.Err(); err != nil {
		return ArchiveRoomResult{}, err
	}

	now := uc.clock.Now()
	if now.IsZero() {
		return ArchiveRoomResult{}, domain.ErrInvalidTime
	}

	alreadyArchived := room.IsArchived()

	// O domínio verifica se a sala pode ser arquivada.
	// Uma sala com participantes ou transmissão ativa será rejeitada.
	if err := room.Archive(now); err != nil {
		return ArchiveRoomResult{}, err
	}

	// Persiste o estado sem remover o registro da sala.
	// A operação é idempotente e permite tentar novamente
	// caso uma persistência anterior tenha falhado.
	if err := uc.persister.PersistArchive(
		ctx,
		room.ID(),
		room,
	); err != nil {
		return ArchiveRoomResult{}, err
	}

	result := ArchiveRoomResult{
		RoomID: room.ID(),
	}

	// Não publica um segundo evento se a sala já estava arquivada.
	if !alreadyArchived {
		result.Events = []Event{
			RoomArchived{
				EventBase: EventBase{
					Room: room.ID(),
					At:   now.UTC(),
				},
			},
		}
	}

	return result, nil
}
