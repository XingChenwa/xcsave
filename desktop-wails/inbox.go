package main

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/wailsapp/wails/v3/pkg/application"
	"net/mail"
	"strings"
	"xcsave/modulehub"
)

type InboxMessage struct {
	ID      int64  `json:"id"`
	Subject string `json:"subject"`
	Body    string `json:"body"`
	Created int64  `json:"created"`
}
type Inbox struct {
	Messages []InboxMessage `json:"messages"`
	Seen     int64          `json:"seen"`
}

func (d *Desktop) profileRequest(path string, body any, into any) error {
	token := strings.TrimPrefix(d.accountAuthorization(), "Bearer ")
	if token == "" {
		return fmt.Errorf("请先登录")
	}
	method := "GET"
	if body != nil {
		method = "POST"
	}
	raw, status, e := d.account.request(context.Background(), method, "/"+path, body, token)
	if status == 401 {
		d.expireAuthorization("Bearer " + token)
		return fmt.Errorf("登录已过期，请重新登录")
	}
	if e != nil {
		return e
	}
	if into != nil {
		return json.Unmarshal(raw, into)
	}
	return nil
}
func (d *Desktop) Messages() (Inbox, error) {
	var data Inbox
	e := d.profileRequest("inbox", nil, &data)
	return data, e
}
func (d *Desktop) ReadMessages(id int64) error {
	return d.profileRequest("inbox/read", map[string]int64{"id": id}, nil)
}
func (d *Desktop) Feedback(ref, body string) error {
	if ref != "" && !shareID.MatchString(ref) {
		return fmt.Errorf("存档编号无效")
	}
	return d.profileRequest("feedback", map[string]string{"ref": ref, "body": body}, nil)
}
func (d *Desktop) SubmitFeedback(ref, email, body string) error {
	if ref != "" && !shareID.MatchString(ref) {
		return fmt.Errorf("存档编号无效")
	}
	email = strings.TrimSpace(email)
	address, err := mail.ParseAddress(email)
	if err != nil || address.Address != email || strings.ContainsAny(email, "\r\n") || len(email) > 254 {
		return fmt.Errorf("请填写有效的联系邮箱")
	}
	return d.profileRequest("feedback", map[string]string{"ref": ref, "email": email, "body": body}, nil)
}
func (d *Desktop) SaveReaction(id, kind string, value bool) error {
	if !shareID.MatchString(id) {
		return fmt.Errorf("存档编号无效")
	}
	return d.profileRequest("saves/"+id+"/reaction", map[string]any{"kind": kind, "value": value}, nil)
}

func (d *Desktop) FeedbackThreads() ([]modulehub.Conversation, error) {
	var data []modulehub.Conversation
	e := d.profileRequest("feedback", nil, &data)
	return data, e
}
func (d *Desktop) FeedbackMessages(id int64) ([]modulehub.Reply, error) {
	var data []modulehub.Reply
	e := d.profileRequest(fmt.Sprintf("feedback/%d", id), nil, &data)
	return data, e
}
func (d *Desktop) SendFeedbackMessage(id int64, body string) (int64, error) {
	if id == 0 {
		var out struct{ ID int64 }
		e := d.profileRequest("feedback", map[string]string{"body": body}, &out)
		return out.ID, e
	}
	return id, d.profileRequest(fmt.Sprintf("feedback/%d", id), map[string]string{"reply": body}, nil)
}
func (d *Desktop) OpenMailSettings() error {
	var result struct{ Token string }
	if e := d.profileRequest("mail/settings", nil, &result); e != nil {
		return e
	}
	if !shareID.MatchString(result.Token) {
		return fmt.Errorf("订阅链接无效")
	}
	return application.Get().Browser.OpenURL(modulehub.WebsiteOrigin + "/mail/" + result.Token)
}
