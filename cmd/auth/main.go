package main

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"log"
	"net"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	_ "modernc.org/sqlite"

	pb "hospital/proto/authpb"
)

const tokenTTL = 15 * time.Minute

type session struct {
	userID    int64
	name      string
	expiresAt time.Time
}

type Service struct {
	pb.UnimplementedAuthServiceServer
	db   *sql.DB
	mu   sync.Mutex
	toks map[string]session
}

func New(db *sql.DB) *Service {
	return &Service{db: db, toks: make(map[string]session)}
}

func (s *Service) Register(_ context.Context, req *pb.RegisterRequest) (*pb.RegisterResponse, error) {
	if req.GetName() == "" || len(req.GetPassword()) < 4 {
		return nil, status.Errorf(codes.InvalidArgument, "name required, password min 4 chars")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(req.GetPassword()), bcrypt.DefaultCost)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "hash failed: %v", err)
	}
	res, err := s.db.Exec("INSERT INTO users (name, password_hash) VALUES (?, ?)", req.GetName(), string(hash))
	if err != nil {
		// Для лабы: единственная реалистичная причина здесь — UNIQUE по имени.
		return nil, status.Errorf(codes.AlreadyExists, "name already taken")
	}
	id, _ := res.LastInsertId()
	return &pb.RegisterResponse{UserId: id}, nil
}

func (s *Service) Login(_ context.Context, req *pb.LoginRequest) (*pb.LoginResponse, error) {
	var id int64
	var name, hash string
	err := s.db.QueryRow("SELECT id, name, password_hash FROM users WHERE name = ?", req.GetName()).
		Scan(&id, &name, &hash)
	if err != nil && err != sql.ErrNoRows {
		return nil, status.Errorf(codes.Internal, "db failed: %v", err)
	}
	// Одинаковая ошибка для «нет такого» и «пароль не тот» — защита от перебора имён.
	if err == sql.ErrNoRows || bcrypt.CompareHashAndPassword([]byte(hash), []byte(req.GetPassword())) != nil {
		return nil, status.Errorf(codes.Unauthenticated, "invalid name or password")
	}
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return nil, status.Errorf(codes.Internal, "token gen failed: %v", err)
	}
	token := hex.EncodeToString(buf)
	s.mu.Lock()
	s.toks[token] = session{userID: id, name: name, expiresAt: time.Now().Add(tokenTTL)}
	s.mu.Unlock()
	return &pb.LoginResponse{Token: token}, nil
}

func (s *Service) ValidateToken(_ context.Context, req *pb.ValidateTokenRequest) (*pb.ValidateTokenResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.toks[req.GetToken()]
	if !ok || time.Now().After(sess.expiresAt) {
		delete(s.toks, req.GetToken())
		return &pb.ValidateTokenResponse{Valid: false}, nil
	}
	// Sliding expiration: каждое успешное использование продлевает жизнь токена.
	sess.expiresAt = time.Now().Add(tokenTTL)
	s.toks[req.GetToken()] = sess
	return &pb.ValidateTokenResponse{Valid: true, UserId: sess.userID, Name: sess.name}, nil
}

func main() {
	db, err := sql.Open("sqlite", "auth.db")
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	_, err = db.Exec(`CREATE TABLE IF NOT EXISTS users (
		id            INTEGER PRIMARY KEY AUTOINCREMENT,
		name          TEXT NOT NULL UNIQUE,
		password_hash TEXT NOT NULL
	)`)
	if err != nil {
		log.Fatal(err)
	}

	lis, err := net.Listen("tcp", ":50051")
	if err != nil {
		log.Fatal(err)
	}
	srv := grpc.NewServer()
	pb.RegisterAuthServiceServer(srv, New(db))
	log.Println("Auth service listening on :50051")
	log.Fatal(srv.Serve(lis))
}