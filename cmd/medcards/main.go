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

	pb "hospital/proto/medcardspb"
	patpb "hospital/proto/patientspb"
)

type Repository struct{ db *sql.DB }

func (r *Repository) Create(c *pb.MedCard) (int64, error) {
	res, err := r.db.Exec(
		"INSERT INTO medcards (patient_id, creation_date, blood_type, chronic_illness, allergy) VALUES (?, ?, ?, ?, ?)",
		c.PatientId, c.CreationDate, c.BloodType, c.ChronicIllness, c.Allergy)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (r *Repository) Get(id int64) (*pb.MedCard, error) {
	var c pb.MedCard
	err := r.db.QueryRow(
		"SELECT id, patient_id, creation_date, blood_type, chronic_illness, allergy FROM medcards WHERE id = ?", id).
		Scan(&c.Id, &c.PatientId, &c.CreationDate, &c.BloodType, &c.ChronicIllness, &c.Allergy)
	if err == sql.ErrNoRows {
		return nil, status.Errorf(codes.NotFound, "medcard not found")
	}
	return &c, err
}

func (r *Repository) GetAll() ([]*pb.MedCard, error) {
	rows, err := r.db.Query("SELECT id, patient_id, creation_date, blood_type, chronic_illness, allergy FROM medcards ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*pb.MedCard
	for rows.Next() {
		var c pb.MedCard
		if err := rows.Scan(&c.Id, &c.PatientId, &c.CreationDate, &c.BloodType, &c.ChronicIllness, &c.Allergy); err != nil {
			return nil, err
		}
		out = append(out, &c)
	}
	return out, rows.Err()
}

func (r *Repository) Update(c *pb.MedCard) error {
	res, err := r.db.Exec(
		"UPDATE medcards SET patient_id=?, creation_date=?, blood_type=?, chronic_illness=?, allergy=? WHERE id=?",
		c.PatientId, c.CreationDate, c.BloodType, c.ChronicIllness, c.Allergy, c.Id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return status.Errorf(codes.NotFound, "medcard not found")
	}
	return nil
}

func (r *Repository) Delete(id int64) error {
	res, err := r.db.Exec("DELETE FROM medcards WHERE id=?", id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return status.Errorf(codes.NotFound, "medcard not found")
	}
	return nil
}

type Service struct {
	pb.UnimplementedMedCardsServiceServer
	repo *Repository
	pat  patpb.PatientsServiceClient
}

// Их NotFound → наш InvalidArgument; их Unavailable → пробрасываем как есть.
func fkError(err error, kind string, id int64) error {
	if err == nil {
		return nil
	}
	if st, ok := status.FromError(err); ok && st.Code() == codes.NotFound {
		return status.Errorf(codes.InvalidArgument, "%s %d not found", kind, id)
	}
	return err
}

func (s *Service) validateRefs(patientID int64) error {
	if _, err := s.pat.Get(context.Background(), &patpb.GetRequest{Id: patientID}); err != nil {
		return fkError(err, "patient", patientID)
	}
	return nil
}

func (s *Service) Create(_ context.Context, req *pb.CreateRequest) (*pb.CreateResponse, error) {
	if err := s.validateRefs(req.GetPatientId()); err != nil {
		return nil, err
	}
	id, err := s.repo.Create(&pb.MedCard{
		PatientId: req.GetPatientId(), CreationDate: req.GetCreationDate(),
		BloodType: req.GetBloodType(), ChronicIllness: req.GetChronicIllness(), Allergy: req.GetAllergy()})
	if err != nil {
		return nil, status.Errorf(codes.Internal, "create failed: %v", err)
	}
	return &pb.CreateResponse{Id: id}, nil
}

func (s *Service) Get(_ context.Context, req *pb.GetRequest) (*pb.MedCard, error) {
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
	if err := s.validateRefs(req.GetPatientId()); err != nil {
		return nil, err
	}
	err := s.repo.Update(&pb.MedCard{
		Id: req.GetId(), PatientId: req.GetPatientId(), CreationDate: req.GetCreationDate(),
		BloodType: req.GetBloodType(), ChronicIllness: req.GetChronicIllness(), Allergy: req.GetAllergy()})
	return &pb.Empty{}, err
}

func (s *Service) Delete(_ context.Context, req *pb.DeleteRequest) (*pb.Empty, error) {
	return &pb.Empty{}, s.repo.Delete(req.GetId())
}

func main() {
	db, err := sql.Open("sqlite", "medcards.db")
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	_, err = db.Exec(`CREATE TABLE IF NOT EXISTS medcards (
		id              INTEGER PRIMARY KEY AUTOINCREMENT,
		patient_id      INTEGER NOT NULL,
		creation_date   TEXT NOT NULL DEFAULT '',
		blood_type      TEXT NOT NULL DEFAULT '',
		chronic_illness TEXT NOT NULL DEFAULT '',
		allergy         TEXT NOT NULL DEFAULT ''
	)`)
	if err != nil {
		log.Fatal(err)
	}

	conn, err := grpc.NewClient("localhost:50055", grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		log.Fatal(err)
	}
	defer conn.Close()

	lis, err := net.Listen("tcp", ":50057")
	if err != nil {
		log.Fatal(err)
	}
	srv := grpc.NewServer()
	pb.RegisterMedCardsServiceServer(srv, &Service{
		repo: &Repository{db: db},
		pat:  patpb.NewPatientsServiceClient(conn),
	})
	log.Println("MedCards service listening on :50057")
	log.Fatal(srv.Serve(lis))
}