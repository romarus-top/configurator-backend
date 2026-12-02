package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"configurator-backend/internal/unitver"
	"configurator-backend/tests/fakengp"
)

func recordModeBody(mode string) string {
	body := strings.Replace(cameraCreateBody("create-mode-"+mode, ""), `"archiveId":`, `"recordMode":"`+mode+`","archiveId":`, 1)
	return body
}

// ПП-2: режим записи строки мастера WebUI при создании камеры. motion — recordingMode on_motion: детектор
// движения заводит NGP, дочерняя строка det берёт его, а не создаёт второй. none — пустая строка, NGP
// значения none не знает (docs/dev-notes/работа/stand_p21_motion.out.txt).
func TestCreateCameraRecordModes(t *testing.T) {
	for _, tc := range []struct{ mode, want string }{{"none", "none"}, {"always", "always"}, {"motion", "none"}} {
		t.Run(tc.mode, func(t *testing.T) {
			e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
			rec := doReq(e.h, http.MethodPost, "/units", recordModeBody(tc.mode))
			var response struct {
				Done []struct {
					Units []struct {
						UID        string         `json:"uid"`
						Kind       string         `json:"kind"`
						Name       string         `json:"name"`
						Properties map[string]any `json:"properties"`
					} `json:"units"`
				} `json:"done"`
				Failed []any `json:"failed"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil || rec.Code != http.StatusOK ||
				len(response.Done) != 1 || len(response.Done[0].Units) != 2 {
				t.Fatalf("создание: %d %s", rec.Code, rec.Body)
			}
			camera, detector := response.Done[0].Units[0], response.Done[0].Units[1]
			if camera.Properties["recordMode"] != tc.want || camera.Properties["archiveId"] != writeArchive {
				t.Fatalf("запись камеры: %v, %v", camera.Properties["recordMode"], camera.Properties["archiveId"])
			}
			if detector.Kind != "det" || detector.Name != "HTTP детектор" {
				t.Fatalf("детектор ответа: %+v", detector)
			}
			list := doReq(e.h, http.MethodGet, "/units?kind=det&parentId="+camera.UID, "")
			var page struct {
				Items []struct {
					UID string `json:"uid"`
				} `json:"items"`
			}
			if err := json.Unmarshal(list.Body.Bytes(), &page); err != nil || len(page.Items) != 1 || page.Items[0].UID != detector.UID {
				t.Fatalf("детекторы камеры: %s", list.Body)
			}
		})
	}
}

// Правка записи существующей камеры в motion по-прежнему отклоняется (К-43).
func TestPatchRecordModeMotionRejected(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	_, version := e.get(t, patchCamera)
	wantProblem(t, e.patch(patchCamera, version, `{"properties":{"recordMode":"motion"}}`), http.StatusUnprocessableEntity, "NOT_SUPPORTED")
}
