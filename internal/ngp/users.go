package ngp

import (
	"context"
	"errors"

	securitypb "configurator-backend/gen/ngp/axxonsoft/bl/security"
)

// UserLogins возвращает отображение uuid пользователя NGP в логин через ListUsers.
func (c *Conn) UserLogins(ctx context.Context) (map[string]string, error) {
	client := securitypb.NewSecurityServiceClient(c.cc)
	result := map[string]string{}
	token := ""
	for range 10000 {
		resp, err := client.ListUsers(ctx, &securitypb.ListUsersRequest{PageSize: 100, PageToken: token})
		if err != nil {
			return nil, err
		}
		for _, user := range resp.GetUsers() {
			result[user.GetIndex()] = user.GetLogin()
		}
		if resp.GetNextPageToken() == "" {
			return result, nil
		}
		if resp.GetNextPageToken() == token {
			return nil, errors.New("ngp: ListUsers зациклил страницы")
		}
		token = resp.GetNextPageToken()
	}
	return nil, errors.New("ngp: ListUsers превысил предел страниц")
}
