package ngp

import (
	"context"

	auditpb "configurator-backend/gen/ngp/axxonsoft/bl/audit"
)

// InjectJournalExport пишет в аудит NGP запись AE_JOURNAL_EXPORT с токеном и
// адресом клиента из ctx. Строки диапазона NGP не разбирает и кладёт в params
// start и end; успех означает постановку в очередь аудита, а не видимость
// записи в ReadEvents (docs/dev-notes/ngp-ответы-4.md, Н-215;
// NGP: ../ngp.axxon/BL/NativeBL/AuditInjectionService.cpp:98-107).
func (c *Conn) InjectJournalExport(ctx context.Context, start, end string) error {
	_, err := auditpb.NewAuditEventInjectorClient(c.cc).InjectNgpJournalExportEvent(ctx,
		&auditpb.InjectNgpJournalExportEventRequest{Start: start, End: end})
	return err
}
