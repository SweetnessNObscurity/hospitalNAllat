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

	pb "hospital/proto/medicationspb"
)

type Repository struct{ db *sql.DB }

func (r *Repository) Create(m *pb.Medication) (int64, error) {
	res, err := r.db.Exec(
		"INSERT INTO medications (name, type, active_ingredient, contraindications) VALUES (?, ?, ?, ?)",
		m.Name, m.Type, m.ActiveIngredient, m.Contraindications)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (r *Repository) Get(id int64) (*pb.Medication, error) {
	var m pb.Medication
	err := r.db.QueryRow(
		"SELECT id, name, type, active_ingredient, contraindications FROM medications WHERE id = ?", id).
		Scan(&m.Id, &m.Name, &m.Type, &m.ActiveIngredient, &m.Contraindications)
	if err == sql.ErrNoRows {
		return nil, status.Errorf(codes.NotFound, "medication not found")
	}
	return &m, err
}

func (r *Repository) GetAll() ([]*pb.Medication, error) {
	rows, err := r.db.Query("SELECT id, name, type, active_ingredient, contraindications FROM medications ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*pb.Medication
	for rows.Next() {
		var m pb.Medication
		if err := rows.Scan(&m.Id, &m.Name, &m.Type, &m.ActiveIngredient, &m.Contraindications); err != nil {
			return nil, err
		}
		out = append(out, &m)
	}
	return out, rows.Err()
}

func (r *Repository) Update(m *pb.Medication) error {
	res, err := r.db.Exec(
		"UPDATE medications SET name=?, type=?, active_ingredient=?, contraindications=? WHERE id=?",
		m.Name, m.Type, m.ActiveIngredient, m.Contraindications, m.Id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return status.Errorf(codes.NotFound, "medication not found")
	}
	return nil
}

func (r *Repository) Delete(id int64) error {
	res, err := r.db.Exec("DELETE FROM medications WHERE id=?", id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return status.Errorf(codes.NotFound, "medication not found")
	}
	return nil
}

type Service struct {
	pb.UnimplementedMedicationsServiceServer
	repo *Repository
}

func (s *Service) Create(_ context.Context, req *pb.CreateRequest) (*pb.CreateResponse, error) {
	id, err := s.repo.Create(&pb.Medication{
		Name: req.GetName(), Type: req.GetType(),
		ActiveIngredient: req.GetActiveIngredient(), Contraindications: req.GetContraindications()})
	if err != nil {
		return nil, status.Errorf(codes.Internal, "create failed: %v", err)
	}
	return &pb.CreateResponse{Id: id}, nil
}

func (s *Service) Get(_ context.Context, req *pb.GetRequest) (*pb.Medication, error) {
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
	err := s.repo.Update(&pb.Medication{
		Id: req.GetId(), Name: req.GetName(), Type: req.GetType(),
		ActiveIngredient: req.GetActiveIngredient(), Contraindications: req.GetContraindications()})
	return &pb.Empty{}, err
}

func (s *Service) Delete(_ context.Context, req *pb.DeleteRequest) (*pb.Empty, error) {
	return &pb.Empty{}, s.repo.Delete(req.GetId())
}

func main() {
	db, err := sql.Open("sqlite", "medications.db")
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	_, err = db.Exec(`CREATE TABLE IF NOT EXISTS medications (
		id                INTEGER PRIMARY KEY AUTOINCREMENT,
		name              TEXT NOT NULL,
		type              TEXT NOT NULL DEFAULT '',
		active_ingredient TEXT NOT NULL DEFAULT '',
		contraindications TEXT NOT NULL DEFAULT ''
	)`)
	if err != nil {
		log.Fatal(err)
	}

	lis, err := net.Listen("tcp", ":50058")
	if err != nil {
		log.Fatal(err)
	}
	srv := grpc.NewServer()
	pb.RegisterMedicationsServiceServer(srv, &Service{repo: &Repository{db: db}})
	log.Println("Medications service listening on :50058")
	log.Fatal(srv.Serve(lis))
}