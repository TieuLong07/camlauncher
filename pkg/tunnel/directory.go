package tunnel

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"
)

const directoryURL = "https://camlauncher-rooms.nguyenhlong2203.workers.dev/v1/"

type RoomInfo struct {
	ID       string `json:"id"`
	Creator  string `json:"creator"`
	Public   bool   `json:"public"`
	Capacity int    `json:"capacity"`
	Count    int    `json:"count"`
	Locked   bool   `json:"locked"`
}

type RoomMember struct {
	Name    string `json:"name"`
	IP      string `json:"ip"`
	Owner   bool   `json:"owner"`
	World   bool   `json:"world"`
	Address string `json:"address"`
	Self    bool   `json:"self"`
}

type RoomStatus struct {
	RoomInfo
	LocalWorldPort int          `json:"localWorldPort"`
	Owner          bool         `json:"owner"`
	Starting       bool         `json:"starting"`
	Notice         string       `json:"notice"`
	Members        []RoomMember `json:"members"`
}

type RoomOptions struct {
	ID       string `json:"id"`
	Public   bool   `json:"public"`
	Capacity int    `json:"capacity"`
	Password string `json:"password"`
	Name     string `json:"name"`
	IP       string `json:"ip"`
}

type peer struct {
	ID    string `json:"id"`
	IP    string `json:"ip"`
	Key   string `json:"key"`
	Name  string `json:"name"`
	World bool   `json:"world"`
}

type admission struct {
	RoomInfo
	Self  string `json:"self"`
	Token string `json:"token"`
	Peers []peer `json:"peers"`
	Owner bool   `json:"owner"`
}

type directoryError struct {
	status  int
	message string
}

func (e *directoryError) Error() string { return e.message }

func directory(ctx context.Context, op string, payload, result any) error {
	var body io.Reader
	method := http.MethodGet
	if payload != nil {
		data, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		body = bytes.NewReader(data)
		method = http.MethodPost
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, directoryURL+op, body)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("không kết nối được danh sách phòng: %w", err)
	}
	defer resp.Body.Close()
	dec := json.NewDecoder(io.LimitReader(resp.Body, 256<<10))
	if resp.StatusCode != 200 {
		var msg struct{ Error string }
		if dec.Decode(&msg) != nil || msg.Error == "" {
			msg.Error = fmt.Sprintf("Dịch vụ phòng trả về HTTP %d", resp.StatusCode)
		}
		return &directoryError{resp.StatusCode, msg.Error}
	}
	if result == nil {
		return nil
	}
	if err := dec.Decode(result); err != nil {
		return errors.New("danh sách phòng không hợp lệ")
	}
	return nil
}
func PublicRooms(ctx context.Context) ([]RoomInfo, error) {
	var rooms []RoomInfo
	err := directory(ctx, "public", nil, &rooms)
	return rooms, err
}
