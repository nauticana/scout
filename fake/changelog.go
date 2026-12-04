package fake

import (
	"context"

	keelmodel "github.com/nauticana/keel/model"
	keelport "github.com/nauticana/keel/port"
)

// ChangeLog is a keel TableLogger that keeps every change it is handed; Err fails LogChange.
type ChangeLog struct {
	Changes []keelmodel.TableChangeLog
	Err     error
}

var _ keelport.TableLogger = (*ChangeLog)(nil)

func (log *ChangeLog) Init() error { return nil }

func (log *ChangeLog) LogChange(_ context.Context, change *keelmodel.TableChangeLog) error {
	if log.Err != nil {
		return log.Err
	}
	log.Changes = append(log.Changes, *change)
	return nil
}

// GetChange finds no change: the fake keeps writes only.
func (log *ChangeLog) GetChange(context.Context, int64, int64, int) (*keelmodel.TableChangeLog, error) {
	return nil, keelport.ErrChangeNotFound
}

func (log *ChangeLog) Close() {}
