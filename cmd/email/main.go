package main

import (
	"context"
	"database/sql"
	"log"
	"net"
	"net/smtp"
	"time"

	"google.golang.org/grpc"
	_ "modernc.org/sqlite"

	pb "hospital/proto/emailpb"
)

const (
	// MailHog запускаем с флагом -smtp-bind-addr :587 (см. ниже).
	// Без флага его SMTP живёт на 1025 — тогда поменяй порт здесь.
	smtpAddr = "localhost:587"
	fromAddr = "hospital@localhost"
)

type Repository struct{ db *sql.DB }

// Журналируем КАЖДУЮ попытку, включая неудачные: отправки аудируемы.
func (r *Repository) logAttempt(to, subject, statusText, errMsg string) (int64, error) {
	res, err := r.db.Exec(
		"INSERT INTO sent_history (recipient, subject, status, error, created_at) VALUES (?, ?, ?, ?, ?)",
		to, subject, statusText, errMsg, time.Now().Format(time.RFC3339))
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

type Service struct {
	pb.UnimplementedEmailServiceServer
	repo *Repository
}

func (s *Service) SendEmail(_ context.Context, req *pb.SendEmailRequest) (*pb.SendEmailResponse, error) {
	msg := []byte("From: " + fromAddr + "\r\n" +
		"To: " + req.GetTo() + "\r\n" +
		"Subject: " + req.GetSubject() + "\r\n" +
		"\r\n" + req.GetBody())

	// smtp.SendMail с nil-auth: MailHog не требует логина/пароля.
	err := smtp.SendMail(smtpAddr, nil, fromAddr, []string{req.GetTo()}, msg)
	if err != nil {
		id, _ := s.repo.logAttempt(req.GetTo(), req.GetSubject(), "failed", err.Error())
		// Ошибку НЕ возвращаем: попытка обработана и записана — это успешная операция журнала.
		return &pb.SendEmailResponse{HistoryId: id, Delivered: false}, nil
	}
	id, _ := s.repo.logAttempt(req.GetTo(), req.GetSubject(), "sent", "")
	return &pb.SendEmailResponse{HistoryId: id, Delivered: true}, nil
}

func main() {
	db, err := sql.Open("sqlite", "email.db")
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	_, err = db.Exec(`CREATE TABLE IF NOT EXISTS sent_history (
		id         INTEGER PRIMARY KEY AUTOINCREMENT,
		recipient  TEXT NOT NULL,
		subject    TEXT NOT NULL DEFAULT '',
		status     TEXT NOT NULL,
		error      TEXT NOT NULL DEFAULT '',
		created_at TEXT NOT NULL
	)`)
	if err != nil {
		log.Fatal(err)
	}

	lis, err := net.Listen("tcp", ":50060")
	if err != nil {
		log.Fatal(err)
	}
	srv := grpc.NewServer()
	pb.RegisterEmailServiceServer(srv, &Service{repo: &Repository{db: db}})
	log.Println("Email service listening on :50060")
	log.Fatal(srv.Serve(lis))
}
