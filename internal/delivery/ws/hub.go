package ws

import (
	"context"
	"server/internal/models"
	"server/internal/service/repository"
	"server/pkg/constants"
)

type Room struct {
	ID      int                `json:"id"`
	Name    string             `json:"name"`
	Clients map[string]*Client `json:"clients"`
}

type Hub struct {
	Rooms      map[int]*Room
	Register   chan *Client
	Unregister chan *Client
	Broadcast  chan *Message
	service    repository.UsersService
}

func NewHub(service repository.UsersService) *Hub {
	return &Hub{
		Rooms:      make(map[int]*Room),
		Register:   make(chan *Client),
		Unregister: make(chan *Client),
		Broadcast:  make(chan *Message, 5),
		service:    service,
	}
}

func (h *Hub) Run() {
	for {
		select {
		case cl := <-h.Register:
			if _, ok := h.Rooms[cl.RoomID]; ok {
				r := h.Rooms[cl.RoomID]

				if _, ok := r.Clients[cl.ID]; !ok {
					r.Clients[cl.ID] = cl

					dto := models.UpdateUserStatus{
						Id:     cl.ID,
						Status: constants.StatusOnline,
					}

					err := h.service.UpdateStatus(context.TODO(), dto)
					if err != nil {
						cl.Logger.Errorln("error:", err)
					}
				}
			}
		case cl := <-h.Unregister:
			if _, ok := h.Rooms[cl.RoomID]; ok {
				if _, ok := h.Rooms[cl.RoomID].Clients[cl.ID]; ok {
					if len(h.Rooms[cl.RoomID].Clients) != 0 {
						h.Broadcast <- &Message{
							Content:    "user left the chat",
							RoomID:     cl.RoomID,
							FromUserId: cl.ID,
							ToUserId:   cl.ToUserId,
						}
					}

					delete(h.Rooms[cl.RoomID].Clients, cl.ID)

					dto := models.UpdateUserStatus{
						Id:     cl.ID,
						Status: constants.StatusOffline,
					}

					err := h.service.UpdateStatus(context.TODO(), dto)
					if err != nil {
						cl.Logger.Errorln("error:", err)
					}

					close(cl.Message)
				}
			}

		case m := <-h.Broadcast:
			if _, ok := h.Rooms[m.RoomID]; ok {

				for _, cl := range h.Rooms[m.RoomID].Clients {
					cl.Message <- m
				}
			}
		}
	}
}
