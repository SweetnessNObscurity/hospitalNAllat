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

	apppb "hospital/proto/appointmentspb"
	cardpb "hospital/proto/medcardspb"
	medpb "hospital/proto/medicationspb"
	pb "hospital/proto/prescriptionspb"
)

type Repository struct{ db *sql.DB }

func (r *Repository) Create(p *pb.Prescription) (int64, error) {
	res, err := r.db.Exec(
		"INSERT INTO prescriptions (appointment_id, medication_id, medcard_id, dosage, scheme, course_duration) VALUES (?, ?, ?, ?, ?, ?)",
		p.AppointmentId, p.MedicationId, p.MedcardId, p.Dosage, p.Scheme, p.CourseDuration)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (r *Repository) Get(id int64) (*pb.Prescription, error) {
	var p pb.Prescription
	err := r.db.QueryRow(
		"SELECT id, appointment_id, medication_id, medcard_id, dosage, scheme, course_duration FROM prescriptions WHERE id = ?", id).
		Scan(&p.Id, &p.AppointmentId, &p.MedicationId, &p.MedcardId, &p.Dosage, &p.Scheme, &p.CourseDuration)
	if err == sql.ErrNoRows {
		return nil, status.Errorf(codes.NotFound, "prescription not found")
	}
	return &p, err
}

func (r *Repository) GetAll() ([]*pb.Prescription, error) {
	rows, err := r.db.Query("SELECT id, appointment_id, medication_id, medcard_id, dosage, scheme, course_duration FROM prescriptions ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*pb.Prescription
	for rows.Next() {
		var p pb.Prescription
		if err := rows.Scan(&p.Id, &p.AppointmentId, &p.MedicationId, &p.MedcardId, &p.Dosage, &p.Scheme, &p.CourseDuration); err != nil {
			return nil, err
		}
		out = append(out, &p)
	}
	return out, rows.Err()
}

func (r *Repository) Update(p *pb.Prescription) error {
	res, err := r.db.Exec(
		"UPDATE prescriptions SET appointment_id=?, medication_id=?, medcard_id=?, dosage=?, scheme=?, course_duration=? WHERE id=?",
		p.AppointmentId, p.MedicationId, p.MedcardId, p.Dosage, p.Scheme, p.CourseDuration, p.Id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return status.Errorf(codes.NotFound, "prescription not found")
	}
	return nil
}

func (r *Repository) Delete(id int64) error {
	res, err := r.db.Exec("DELETE FROM prescriptions WHERE id=?", id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return status.Errorf(codes.NotFound, "prescription not found")
	}
	return nil
}

type Service struct {
	pb.UnimplementedPrescriptionsServiceServer
	repo *Repository
	app  apppb.AppointmentsServiceClient
	med  medpb.MedicationsServiceClient
	card cardpb.MedCardsServiceClient
}

func fkError(err error, kind string, id int64) error {
	if err == nil {
		return nil
	}
	if st, ok := status.FromError(err); ok && st.Code() == codes.NotFound {
		return status.Errorf(codes.InvalidArgument, "%s %d not found", kind, id)
	}
	return err
}

// Вершина графа зависимостей: три ссылки, три проверочных вызова.
func (s *Service) validateRefs(appID, medID, cardID int64) error {
	if _, err := s.app.Get(context.Background(), &apppb.GetRequest{Id: appID}); err != nil {
		return fkError(err, "appointment", appID)
	}
	if _, err := s.med.Get(context.Background(), &medpb.GetRequest{Id: medID}); err != nil {
		return fkError(err, "medication", medID)
	}
	if _, err := s.card.Get(context.Background(), &cardpb.GetRequest{Id: cardID}); err != nil {
		return fkError(err, "medcard", cardID)
	}
	return nil
}

func (s *Service) Create(_ context.Context, req *pb.CreateRequest) (*pb.CreateResponse, error) {
	if err := s.validateRefs(req.GetAppointmentId(), req.GetMedicationId(), req.GetMedcardId()); err != nil {
		return nil, err
	}
	id, err := s.repo.Create(&pb.Prescription{
		AppointmentId: req.GetAppointmentId(), MedicationId: req.GetMedicationId(), MedcardId: req.GetMedcardId(),
		Dosage: req.GetDosage(), Scheme: req.GetScheme(), CourseDuration: req.GetCourseDuration()})
	if err != nil {
		return nil, status.Errorf(codes.Internal, "create failed: %v", err)
	}
	return &pb.CreateResponse{Id: id}, nil
}

func (s *Service) Get(_ context.Context, req *pb.GetRequest) (*pb.Prescription, error) {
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
	if err := s.validateRefs(req.GetAppointmentId(), req.GetMedicationId(), req.GetMedcardId()); err != nil {
		return nil, err
	}
	err := s.repo.Update(&pb.Prescription{
		Id: req.GetId(), AppointmentId: req.GetAppointmentId(), MedicationId: req.GetMedicationId(),
		MedcardId: req.GetMedcardId(), Dosage: req.GetDosage(), Scheme: req.GetScheme(), CourseDuration: req.GetCourseDuration()})
	return &pb.Empty{}, err
}

func (s *Service) Delete(_ context.Context, req *pb.DeleteRequest) (*pb.Empty, error) {
	return &pb.Empty{}, s.repo.Delete(req.GetId())
}

func main() {
	db, err := sql.Open("sqlite", "prescriptions.db")
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	_, err = db.Exec(`CREATE TABLE IF NOT EXISTS prescriptions (
		id              INTEGER PRIMARY KEY AUTOINCREMENT,
		appointment_id  INTEGER NOT NULL,
		medication_id   INTEGER NOT NULL,
		medcard_id      INTEGER NOT NULL,
		dosage          TEXT NOT NULL DEFAULT '',
		scheme          TEXT NOT NULL DEFAULT '',
		course_duration TEXT NOT NULL DEFAULT ''
	)`)
	if err != nil {
		log.Fatal(err)
	}

	connApp, err := grpc.NewClient("localhost:50056", grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		log.Fatal(err)
	}
	defer connApp.Close()
	connMed, err := grpc.NewClient("localhost:50058", grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		log.Fatal(err)
	}
	defer connMed.Close()
	connCard, err := grpc.NewClient("localhost:50057", grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		log.Fatal(err)
	}
	defer connCard.Close()

	lis, err := net.Listen("tcp", ":50059")
	if err != nil {
		log.Fatal(err)
	}
	srv := grpc.NewServer()
	pb.RegisterPrescriptionsServiceServer(srv, &Service{
		repo: &Repository{db: db},
		app:  apppb.NewAppointmentsServiceClient(connApp),
		med:  medpb.NewMedicationsServiceClient(connMed),
		card: cardpb.NewMedCardsServiceClient(connCard),
	})
	log.Println("Prescriptions service listening on :50059")
	log.Fatal(srv.Serve(lis))
}
