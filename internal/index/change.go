package index

// Типы изменений, которые Diff отдаёт потоку SSE (ADR-019, план 0.3, раздел 3.4).
const (
	ChangeCreated     = "entity.created"
	ChangeChanged     = "entity.changed"
	ChangeDeleted     = "entity.deleted"
	ChangeTreeChanged = "tree.changed"
)

// Change — одно изменение между двумя снимками индекса.
//
// Для entity.*: Kind, UID, Version, StatusOnly и Near. Near — объекты, наблюдение
// за которыми доставляет событие: сам объект, родитель, сервер, папки; домен — только
// у объекта без родителя (../consolem/api/server.js:1111-1118). Для удалённого объекта
// Near считается по старому снимку.
//
// Для tree.changed: Layout и ParentIDs — раскладка (folders, servers, archives,
// detectors) и узлы, у которых сменился состав детей. Near пуст: tree.changed
// уходит всем потокам пользователя.
type Change struct {
	Type       string
	Kind       string
	UID        string
	Version    string
	StatusOnly bool
	Near       []string
	Layout     string
	ParentIDs  []string
}
