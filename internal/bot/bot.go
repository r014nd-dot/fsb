// Package bot runs the Telegram side of fsb: it copies media sent to the bot
// into LOG_CHANNEL, replies with stream links and downloads chunks on demand.
package bot

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/gotd/log/logslog"
	"github.com/gotd/td/session"
	"github.com/gotd/td/telegram"
	"github.com/gotd/td/telegram/message"
	"github.com/gotd/td/telegram/updates"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"

	"github.com/r014nd-dot/fsb/internal/config"
	"github.com/r014nd-dot/fsb/internal/stream"
)

const cacheTTL = time.Hour

type Bot struct {
	cfg     *config.Config
	baseURL string
	log     *slog.Logger
	client  *telegram.Client
	api     *tg.Client
	sender  *message.Sender
	channel *tg.InputChannel

	runUpdates func(ctx context.Context, selfID int64) error

	mu    sync.Mutex
	cache map[int]*entry
}

type entry struct {
	file    stream.File
	loc     tg.InputFileLocationClass
	dc      int
	expires time.Time
}

func New(cfg *config.Config, baseURL string, logger *slog.Logger, tdLogger *slog.Logger) *Bot {
	b := &Bot{cfg: cfg, baseURL: baseURL, log: logger, cache: map[int]*entry{}}

	dispatcher := tg.NewUpdateDispatcher()
	dispatcher.OnNewMessage(b.onNewMessage)
	gaps := updates.New(updates.Config{Handler: dispatcher, Logger: logslog.New(tdLogger)})

	var storage telegram.SessionStorage = &session.StorageMemory{}
	if cfg.UseSessionFile {
		storage = &session.FileStorage{Path: cfg.SessionFile}
	}
	b.client = telegram.NewClient(cfg.APIID, cfg.APIHash, telegram.Options{
		Logger:         logslog.New(tdLogger),
		SessionStorage: storage,
		UpdateHandler:  gaps,
	})
	b.api = b.client.API()
	b.sender = message.NewSender(b.api)

	b.runUpdates = func(ctx context.Context, selfID int64) error {
		return gaps.Run(ctx, b.api, selfID, updates.AuthOptions{IsBot: true})
	}
	return b
}

// Run connects, logs in, resolves LOG_CHANNEL, calls ready and then handles
// updates until ctx is cancelled.
func (b *Bot) Run(ctx context.Context, ready func(ctx context.Context) error) error {
	return b.client.Run(ctx, func(ctx context.Context) error {
		status, err := b.client.Auth().Status(ctx)
		if err != nil {
			return fmt.Errorf("auth status: %w", err)
		}
		if !status.Authorized {
			if _, err := b.client.Auth().Bot(ctx, b.cfg.BotToken); err != nil {
				return fmt.Errorf("bot login: %w", err)
			}
		}
		self, err := b.client.Self(ctx)
		if err != nil {
			return fmt.Errorf("get self: %w", err)
		}
		if err := b.resolveChannel(ctx); err != nil {
			return err
		}
		b.log.Info("logged in", "bot", "@"+self.Username, "log_channel", b.cfg.LogChannel)

		errc := make(chan error, 2)
		go func() { errc <- ready(ctx) }()
		go func() { errc <- b.runUpdates(ctx, self.ID) }()
		return <-errc
	})
}

func (b *Bot) resolveChannel(ctx context.Context) error {
	// Bots may use access_hash 0 for channels they are a member of.
	res, err := b.api.ChannelsGetChannels(ctx, []tg.InputChannelClass{&tg.InputChannel{ChannelID: b.cfg.LogChannel}})
	if err != nil {
		return fmt.Errorf("resolve LOG_CHANNEL (is the bot an admin there?): %w", err)
	}
	for _, c := range res.GetChats() {
		if ch, ok := c.(*tg.Channel); ok && ch.ID == b.cfg.LogChannel {
			b.channel = ch.AsInput()
			return nil
		}
	}
	return errors.New("resolve LOG_CHANNEL: channel not returned by Telegram")
}

func (b *Bot) onNewMessage(ctx context.Context, e tg.Entities, u *tg.UpdateNewMessage) error {
	msg, ok := u.Message.(*tg.Message)
	if !ok || msg.Out {
		return nil
	}
	from, ok := msg.PeerID.(*tg.PeerUser)
	if !ok {
		return nil
	}
	user, ok := e.Users[from.UserID]
	if !ok {
		return nil
	}
	peer := user.AsInputPeer()
	reply := func(text string) error {
		_, err := b.sender.To(peer).Reply(msg.ID).Text(ctx, text)
		return err
	}

	if msg.Media == nil {
		return reply("Send me a file, video, audio or photo and I'll reply with a streaming link.")
	}
	if _, _, _, ok := fileFromMedia(msg.Media); !ok {
		return reply("This kind of message isn't supported. Send a file, video, audio or photo.")
	}

	logID, err := b.forward(ctx, peer, msg.ID)
	if err != nil {
		b.log.Error("forward to LOG_CHANNEL failed", "user", from.UserID, "err", err)
		return reply("Couldn't store the file, please try again later.")
	}
	f, err := b.File(ctx, logID)
	if err != nil {
		b.log.Error("read forwarded message failed", "msg", logID, "err", err)
		return reply("Couldn't read the stored file, please try again later.")
	}
	b.log.Info("new link", "user", from.UserID, "msg", logID, "name", f.Name, "size", f.Size)
	return reply(fmt.Sprintf("%s\n%s\n\nStream: %s\nDownload: %s",
		f.Name, humanSize(f.Size),
		stream.URL(b.baseURL, f, b.cfg.HashLength, false),
		stream.URL(b.baseURL, f, b.cfg.HashLength, true)))
}

func (b *Bot) forward(ctx context.Context, from tg.InputPeerClass, msgID int) (int, error) {
	res, err := b.api.MessagesForwardMessages(ctx, &tg.MessagesForwardMessagesRequest{
		FromPeer:   from,
		ID:         []int{msgID},
		RandomID:   []int64{randomID()},
		ToPeer:     &tg.InputPeerChannel{ChannelID: b.channel.ChannelID, AccessHash: b.channel.AccessHash},
		DropAuthor: true,
	})
	if err != nil {
		return 0, err
	}
	var list []tg.UpdateClass
	switch r := res.(type) {
	case *tg.Updates:
		list = r.Updates
	case *tg.UpdatesCombined:
		list = r.Updates
	}
	for _, u := range list {
		if m, ok := u.(*tg.UpdateNewChannelMessage); ok {
			return m.Message.GetID(), nil
		}
	}
	return 0, fmt.Errorf("no channel message in %T", res)
}

// File implements stream.Source.
func (b *Bot) File(ctx context.Context, messageID int) (*stream.File, error) {
	e, err := b.lookup(ctx, messageID, false)
	if err != nil {
		return nil, err
	}
	f := e.file
	return &f, nil
}

// Chunk implements stream.Source.
func (b *Bot) Chunk(ctx context.Context, f *stream.File, offset int64, limit int) ([]byte, error) {
	e, err := b.lookup(ctx, f.MessageID, false)
	if err != nil {
		return nil, err
	}
	data, err := b.getFile(ctx, e, offset, limit)
	if tgerr.Is(err, "FILE_REFERENCE_EXPIRED", "FILE_REFERENCE_INVALID") {
		if e, err = b.lookup(ctx, f.MessageID, true); err != nil {
			return nil, err
		}
		data, err = b.getFile(ctx, e, offset, limit)
	}
	return data, err
}

func (b *Bot) getFile(ctx context.Context, e *entry, offset int64, limit int) ([]byte, error) {
	inv, err := b.client.FileDC(ctx, e.dc)
	if err != nil {
		return nil, err
	}
	for {
		res, err := tg.NewClient(inv).UploadGetFile(ctx, &tg.UploadGetFileRequest{Location: e.loc, Offset: offset, Limit: limit})
		if d, ok := tgerr.AsFloodWait(err); ok {
			select {
			case <-time.After(d):
				continue
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		if err != nil {
			return nil, err
		}
		file, ok := res.(*tg.UploadFile)
		if !ok {
			return nil, fmt.Errorf("unexpected %T", res)
		}
		return file.Bytes, nil
	}
}

func (b *Bot) lookup(ctx context.Context, messageID int, refresh bool) (*entry, error) {
	now := time.Now()
	b.mu.Lock()
	e, ok := b.cache[messageID]
	b.mu.Unlock()
	if ok && !refresh && now.Before(e.expires) {
		return e, nil
	}

	res, err := b.api.ChannelsGetMessages(ctx, &tg.ChannelsGetMessagesRequest{
		Channel: b.channel,
		ID:      []tg.InputMessageClass{&tg.InputMessageID{ID: messageID}},
	})
	if err != nil {
		return nil, err
	}
	msgs, ok := res.(tg.ModifiedMessagesMessages)
	if !ok {
		return nil, fmt.Errorf("unexpected %T", res)
	}
	var msg *tg.Message
	for _, m := range msgs.GetMessages() {
		if mm, ok := m.(*tg.Message); ok && mm.ID == messageID {
			msg = mm
		}
	}
	if msg == nil || msg.Media == nil {
		return nil, stream.ErrNotFound
	}
	loc, dc, file, ok := fileFromMedia(msg.Media)
	if !ok {
		return nil, stream.ErrNotFound
	}
	file.MessageID = messageID
	e = &entry{file: file, loc: loc, dc: dc, expires: now.Add(cacheTTL)}

	b.mu.Lock()
	for id, old := range b.cache {
		if now.After(old.expires) {
			delete(b.cache, id)
		}
	}
	b.cache[messageID] = e
	b.mu.Unlock()
	return e, nil
}

func randomID() int64 {
	var buf [8]byte
	_, _ = rand.Read(buf[:])
	return int64(binary.LittleEndian.Uint64(buf[:]))
}

func humanSize(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.2f %ciB", float64(n)/float64(div), "KMGTPE"[exp])
}
