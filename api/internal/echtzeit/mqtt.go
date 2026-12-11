package echtzeit

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"
	mqtt "github.com/mochi-mqtt/server/v2"
	"github.com/mochi-mqtt/server/v2/listeners"
	"github.com/mochi-mqtt/server/v2/packets"
)

// Broker ist der eingebaute MQTT-Broker. Geräte melden sich mit ihrem Pseudonym als
// Benutzername und ihrem Token als Passwort an. Jedes Gerät darf nur auf sein eigenes
// Live-Thema senden und nur sein eigenes Signal lesen:
//
//	senden:  eeg/v1/<gemeinschaft>/live/<pseudonym>    {"e_wh": -142} oder {"p_w": 850}
//	lesen:   eeg/v1/<gemeinschaft>/signal/<pseudonym>  (bleibt am Broker liegen)
type Broker struct {
	srv    *mqtt.Server
	dienst *Dienst
	mu     sync.Mutex
	// angemeldete Geräte je MQTT-Client-ID
	geraete map[string]Geraet
}

func LiveThema(g Geraet) string   { return "eeg/v1/" + g.Gemeinschaft + "/live/" + g.Pseudonym }
func SignalThema(g Geraet) string { return "eeg/v1/" + g.Gemeinschaft + "/signal/" + g.Pseudonym }

// StarteBroker öffnet den Broker auf tcpAdresse (z. B. ":1883") und, wenn angegeben,
// zusätzlich als WebSocket auf wsAdresse (für einen vorgeschalteten HTTPS-Proxy).
func StarteBroker(d *Dienst, tcpAdresse, wsAdresse string, log *slog.Logger) (*Broker, error) {
	b := &Broker{dienst: d, geraete: map[string]Geraet{}}
	b.srv = mqtt.New(&mqtt.Options{InlineClient: true, Logger: log.With("teil", "mqtt")})
	if err := b.srv.AddHook(&brokerHook{b: b}, nil); err != nil {
		return nil, err
	}
	if tcpAdresse != "" {
		if err := b.srv.AddListener(listeners.NewTCP(listeners.Config{ID: "tcp", Address: tcpAdresse})); err != nil {
			return nil, err
		}
	}
	if wsAdresse != "" {
		if err := b.srv.AddListener(listeners.NewWebsocket(listeners.Config{ID: "ws", Address: wsAdresse})); err != nil {
			return nil, err
		}
	}
	if err := b.srv.Serve(); err != nil {
		return nil, err
	}
	return b, nil
}

// Signal legt das Signal eines Geräts auf sein Thema (retained).
func (b *Broker) Signal(g Geraet, s Signal) {
	if payload, err := json.Marshal(s); err == nil {
		_ = b.srv.Publish(SignalThema(g), payload, true, 0)
	}
}

// Verbunden liefert die gerade angemeldeten Geräte und trennt gesperrte.
func (b *Broker) Verbunden() []uuid.UUID {
	b.mu.Lock()
	kopie := make(map[string]Geraet, len(b.geraete))
	for k, g := range b.geraete {
		kopie[k] = g
	}
	b.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var out []uuid.UUID
	for clientID, g := range kopie {
		if _, err := b.dienst.sp.geraet(ctx, g.ID); err == ErrNichtGefunden {
			if cl, ok := b.srv.Clients.Get(clientID); ok {
				cl.Stop(packets.ErrNotAuthorized)
			}
			// liegengebliebenes Signal entfernen
			_ = b.srv.Publish(SignalThema(g), nil, true, 0)
			continue
		}
		out = append(out, g.ID)
	}
	return out
}

type brokerHook struct {
	mqtt.HookBase
	b *Broker
}

func (h *brokerHook) ID() string { return "echtzeit" }

func (h *brokerHook) Provides(x byte) bool {
	return bytes.Contains([]byte{mqtt.OnConnectAuthenticate, mqtt.OnACLCheck, mqtt.OnPublish, mqtt.OnDisconnect}, []byte{x})
}

func (h *brokerHook) OnConnectAuthenticate(cl *mqtt.Client, pk packets.Packet) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	g, err := h.b.dienst.GeraetPerToken(ctx, string(pk.Connect.Password))
	if err != nil || g.Pseudonym != string(pk.Connect.Username) {
		return false
	}
	h.b.dienst.sp.abrufMerken(ctx, g.ID)
	h.b.mu.Lock()
	h.b.geraete[cl.ID] = g
	h.b.mu.Unlock()
	return true
}

func (h *brokerHook) geraet(cl *mqtt.Client) (Geraet, bool) {
	h.b.mu.Lock()
	defer h.b.mu.Unlock()
	g, ok := h.b.geraete[cl.ID]
	return g, ok
}

func (h *brokerHook) OnACLCheck(cl *mqtt.Client, topic string, write bool) bool {
	g, ok := h.geraet(cl)
	if !ok {
		return false
	}
	if write {
		return topic == LiveThema(g)
	}
	return topic == SignalThema(g)
}

func (h *brokerHook) OnPublish(cl *mqtt.Client, pk packets.Packet) (packets.Packet, error) {
	if cl.Net.Inline {
		return pk, nil
	}
	g, ok := h.geraet(cl)
	if !ok || pk.TopicName != LiveThema(g) || len(pk.Payload) > 4096 {
		return pk, packets.ErrRejectPacket
	}
	var m Meldung
	if err := json.Unmarshal(pk.Payload, &m); err != nil {
		return pk, packets.ErrRejectPacket
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := h.b.dienst.Melde(ctx, g, m); err != nil {
		return pk, packets.ErrRejectPacket
	}
	// Live-Meldungen werden nicht weiterverteilt und nicht aufbewahrt.
	pk.FixedHeader.Retain = false
	return pk, nil
}

func (h *brokerHook) OnDisconnect(cl *mqtt.Client, _ error, _ bool) {
	h.b.mu.Lock()
	delete(h.b.geraete, cl.ID)
	h.b.mu.Unlock()
}
