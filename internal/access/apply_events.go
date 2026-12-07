package access

import "context"

func (s *Service) noteApplyVersion(version string) {
	s.lastVersion.Store(version)
}

// Poll публикует изменение access/version, записанное другим экземпляром. Первое чтение только
// запоминает базу: старое состояние при старте не считается событием. Своя запись отмечается
// noteApplyVersion, поэтому дубля сразу после Apply нет.
func (s *Service) Poll(ctx context.Context) error {
	var version string
	if err := s.do(ctx, func(system context.Context) error {
		record, found, err := s.versions.Read(system)
		if err != nil {
			return err
		}
		if found {
			version = record.Version()
		}
		return nil
	}); err != nil {
		return err
	}
	previous := s.lastVersion.Load()
	if previous == nil {
		s.lastVersion.Store(version)
		return nil
	}
	if previous.(string) == version {
		return nil
	}
	s.lastVersion.Store(version)
	if version != "" {
		publishApplyVersion(s.Publisher, version)
	}
	return nil
}
