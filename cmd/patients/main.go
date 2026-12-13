package main

import (
	"context"
	"database/sql"
	"log"
	"net"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	_ "modernc.org/sqlite"

	pb "hospital/proto/patientspb"
	wardpb "hospital/proto/wardspb"
)

type Repository struct{ db *sql.DB }

func (r *Repository) Create(p *pb.Patient) (int64, error) {
	res, err := r.db.Exec(
		"INSERT INTO patients (ward_id, fio, date_of_birth, gender, phone, email) VALUES (?, ?, ?, ?, ?, ?)",
		p.WardId, p.Fio, p.DateOfBirth, p.Gender, p.Phone, p.Email)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (r *Repository) Get(id int64) (*pb.Patient, error) {
	var p pb.Patient
	err := r.db.QueryRow(
		"SELECT id, ward_id, fio, date_of_birth, gender, phone, email FROM patients WHERE id = ?", id).
		Scan(&p.Id, &p.WardId, &p.Fio, &p.DateOfBirth, &p.Gender, &p.Phone, &p.Email)
	if err == sql.ErrNoRows {
		return nil, status.Errorf(codes.NotFound, "patient not found")
	}
	return &p, err
}

func (r *Repository) GetAll() ([]*pb.Patient, error) {
	rows, err := r.db.Query("SELECT id, ward_id, fio, date_of_birth, gender, phone, email FROM patients ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*pb.Patient
	for rows.Next() {
		var p pb.Patient
		if err := rows.Scan(&p.Id, &p.WardId, &p.Fio, &p.DateOfBirth, &p.Gender, &p.Phone, &p.Email); err != nil {
			return nil, err
		}
		out = append(out, &p)
	}
	return out, rows.Err()
}

func (r *Repository) Update(p *pb.Patient) error {
	res, err := r.db.Exec(
		"UPDATE patients SET ward_id=?, fio=?, date_of_birth=?, gender=?, phone=?, email=? WHERE id=?",
		p.WardId, p.Fio, p.DateOfBirth, p.Gender, p.Phone, p.Email, p.Id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return status.Errorf(codes.NotFound, "patient not found")
	}
	return nil
}

func (r *Repository) Delete(id int64) error {
	res, err := r.db.Exec("DELETE FROM patients WHERE id=?", id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return status.Errorf(codes.NotFound, "patient not found")
	}
	return nil
}

type Service struct {
	pb.UnimplementedPatientsServiceServer
	repo *Repository
	ward wardpb.WardsServiceClient
}

// FK-проверка: палата должна существовать.
// Их NotFound → наш InvalidArgument; их Unavailable → пробрасываем как есть.
func (s *Service) validateWard(id int64) error {
	_, err := s.ward.Get(context.Background(), &wardpb.GetRequest{Id: id})
	if err == nil {
		return nil
	}
	if st, ok := status.FromError(err); ok && st.Code() == codes.NotFound {
		return status.Errorf(codes.InvalidArgument, "ward %d not found", id)
	}
	return err
}

func (s *Service) Create(_ context.Context, req *pb.CreateRequest) (*pb.CreateResponse, error) {
	if err := s.validateWard(req.GetWardId()); err != nil {
		return nil, err
	}
	id, err := s.repo.Create(&pb.Patient{
		WardId: req.GetWardId(), Fio: req.GetFio(), DateOfBirth: req.GetDateOfBirth(),
		Gender: req.GetGender(), Phone: req.GetPhone(), Email: req.GetEmail()})
	if err != nil {
		return nil, status.Errorf(codes.Internal, "create failed: %v", err)
	}
	return &pb.CreateResponse{Id: id}, nil
}

func (s *Service) Get(_ context.Context, req *pb.GetRequest) (*pb.Patient, error) {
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
	if err := s.validateWard(req.GetWardId()); err != nil {
		return nil, err
	}
	err := s.repo.Update(&pb.Patient{
		Id: req.GetId(), WardId: req.GetWardId(), Fio: req.GetFio(), DateOfBirth: req.GetDateOfBirth(),
		Gender: req.GetGender(), Phone: req.GetPhone(), Email: req.GetEmail()})
	return &pb.Empty{}, err
}

func (s *Service) Delete(_ context.Context, req *pb.DeleteRequest) (*pb.Empty, error) {
	return &pb.Empty{}, s.repo.Delete(req.GetId())
}

func main() {
	db, err := sql.Open("sqlite", "patients.db")
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	_, err = db.Exec(`CREATE TABLE IF NOT EXISTS patients (
		id            INTEGER PRIMARY KEY AUTOINCREMENT,
		ward_id       INTEGER NOT NULL,
		fio           TEXT NOT NULL,
		date_of_birth TEXT NOT NULL DEFAULT '',
		gender        TEXT NOT NULL DEFAULT '',
		phone         TEXT NOT NULL DEFAULT '',
		email         TEXT NOT NULL DEFAULT ''
	)`)
	if err != nil {
		log.Fatal(err)
	}

	conn, err := grpc.NewClient("localhost:50054", grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		log.Fatal(err)
	}
	defer conn.Close()

	lis, err := net.Listen("tcp", ":50055")
	if err != nil {
		log.Fatal(err)
	}
	srv := grpc.NewServer()
	pb.RegisterPatientsServiceServer(srv, &Service{
		repo: &Repository{db: db},
		ward: wardpb.NewWardsServiceClient(conn),
	})
	log.Println("Patients service listening on :50055")
	log.Fatal(srv.Serve(lis))
}