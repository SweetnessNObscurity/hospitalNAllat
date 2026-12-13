package main

import (
	"context"
	"database/sql"
	"log"
	"net"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	_ "modernc.org/sqlite"

	pb "hospital/proto/departmentspb"
)

// Repository — прямое SQL, без отдельного слоя. Для справочника достаточно.
type Repository struct {
	db *sql.DB
}

func (r *Repository) Create(name, phone string) (int64, error) {
	res, err := r.db.Exec("INSERT INTO departments (name, phone) VALUES (?, ?)", name, phone)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (r *Repository) Get(id int64) (*pb.Department, error) {
	var d pb.Department
	err := r.db.QueryRow("SELECT id, name, phone FROM departments WHERE id = ?", id).
		Scan(&d.Id, &d.Name, &d.Phone)
	if err == sql.ErrNoRows {
		return nil, status.Errorf(codes.NotFound, "department not found")
	}
	return &d, err
}

func (r *Repository) GetAll() ([]*pb.Department, error) {
	rows, err := r.db.Query("SELECT id, name, phone FROM departments ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*pb.Department
	for rows.Next() {
		var d pb.Department
		if err := rows.Scan(&d.Id, &d.Name, &d.Phone); err != nil {
			return nil, err
		}
		out = append(out, &d)
	}
	return out, rows.Err()
}

func (r *Repository) Update(id int64, name, phone string) error {
	res, err := r.db.Exec("UPDATE departments SET name=?, phone=? WHERE id=?", name, phone, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return status.Errorf(codes.NotFound, "department not found")
	}
	return nil
}

func (r *Repository) Delete(id int64) error {
	res, err := r.db.Exec("DELETE FROM departments WHERE id=?", id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return status.Errorf(codes.NotFound, "department not found")
	}
	return nil
}

// Service — реализация сгенерированного интерфейса. Встраиваем Unimplemented-заглушку.
type Service struct {
	pb.UnimplementedDepartmentsServiceServer
	repo *Repository
}

func (s *Service) Create(_ context.Context, req *pb.CreateRequest) (*pb.CreateResponse, error) {
	id, err := s.repo.Create(req.GetName(), req.GetPhone())
	if err != nil {
		return nil, status.Errorf(codes.Internal, "create failed: %v", err)
	}
	return &pb.CreateResponse{Id: id}, nil
}

func (s *Service) Get(_ context.Context, req *pb.GetRequest) (*pb.Department, error) {
	return s.repo.Get(req.GetId())
}

func (s *Service) GetAll(_ context.Context, _ *pb.GetAllRequest) (*pb.GetAllResponse, error) {
	items, err := s.repo.GetAll()
	if err != nil {
		return nil, status.Errorf(codes.Internal, "list failed: %v", err)
	}
	return &pb.GetAllResponse{Items: items}, nil
}

func (s *Service) Update(_ context.Context, req *pb.UpdateRequest) (*pb.Empty, error) {
	if err := s.repo.Update(req.GetId(), req.GetName(), req.GetPhone()); err != nil {
		return nil, err
	}
	return &pb.Empty{}, nil
}

func (s *Service) Delete(_ context.Context, req *pb.DeleteRequest) (*pb.Empty, error) {
	if err := s.repo.Delete(req.GetId()); err != nil {
		return nil, err
	}
	return &pb.Empty{}, nil
}

func main() {
	db, err := sql.Open("sqlite", "departments.db")
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()

	_, err = db.Exec(`CREATE TABLE IF NOT EXISTS departments (
		id    INTEGER PRIMARY KEY AUTOINCREMENT,
		name  TEXT NOT NULL,
		phone TEXT NOT NULL DEFAULT ''
	)`)
	if err != nil {
		log.Fatal(err)
	}

	lis, err := net.Listen("tcp", ":50052")
	if err != nil {
		log.Fatal(err)
	}
	srv := grpc.NewServer()
	pb.RegisterDepartmentsServiceServer(srv, &Service{repo: &Repository{db: db}})

	log.Println("Departments service listening on :50052")
	log.Fatal(srv.Serve(lis))
}
