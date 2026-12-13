package main

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"net"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	_ "modernc.org/sqlite"

	pb "hospital/proto/appointmentspb"
	docpb "hospital/proto/doctorspb"
	emailpb "hospital/proto/emailpb"
	patpb "hospital/proto/patientspb"
)

type Repository struct{ db *sql.DB }

func (r *Repository) Create(a *pb.Appointment) (int64, error) {
	res, err := r.db.Exec(
		"INSERT INTO appointments (patient_id, doctor_id, appointment_date, complaints, diagnose) VALUES (?, ?, ?, ?, ?)",
		a.PatientId, a.DoctorId, a.AppointmentDate, a.Complaints, a.Diagnose)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (r *Repository) Get(id int64) (*pb.Appointment, error) {
	var a pb.Appointment
	err := r.db.QueryRow(
		"SELECT id, patient_id, doctor_id, appointment_date, complaints, diagnose FROM appointments WHERE id = ?", id).
		Scan(&a.Id, &a.PatientId, &a.DoctorId, &a.AppointmentDate, &a.Complaints, &a.Diagnose)
	if err == sql.ErrNoRows {
		return nil, status.Errorf(codes.NotFound, "appointment not found")
	}
	return &a, err
}

func (r *Repository) GetAll() ([]*pb.Appointment, error) {
	rows, err := r.db.Query("SELECT id, patient_id, doctor_id, appointment_date, complaints, diagnose FROM appointments ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*pb.Appointment
	for rows.Next() {
		var a pb.Appointment
		if err := rows.Scan(&a.Id, &a.PatientId, &a.DoctorId, &a.AppointmentDate, &a.Complaints, &a.Diagnose); err != nil {
			return nil, err
		}
		out = append(out, &a)
	}
	return out, rows.Err()
}

func (r *Repository) Update(a *pb.Appointment) error {
	res, err := r.db.Exec(
		"UPDATE appointments SET patient_id=?, doctor_id=?, appointment_date=?, complaints=?, diagnose=? WHERE id=?",
		a.PatientId, a.DoctorId, a.AppointmentDate, a.Complaints, a.Diagnose, a.Id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return status.Errorf(codes.NotFound, "appointment not found")
	}
	return nil
}

func (r *Repository) Delete(id int64) error {
	res, err := r.db.Exec("DELETE FROM appointments WHERE id=?", id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return status.Errorf(codes.NotFound, "appointment not found")
	}
	return nil
}

type Service struct {
	pb.UnimplementedAppointmentsServiceServer
	repo *Repository
	pat  patpb.PatientsServiceClient
	doc  docpb.DoctorsServiceClient
	mail emailpb.EmailServiceClient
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

func (s *Service) validateRefs(patientID, doctorID int64) error {
	if _, err := s.pat.Get(context.Background(), &patpb.GetRequest{Id: patientID}); err != nil {
		return fkError(err, "patient", patientID)
	}
	if _, err := s.doc.Get(context.Background(), &docpb.GetRequest{Id: doctorID}); err != nil {
		return fkError(err, "doctor", doctorID)
	}
	return nil
}

func (s *Service) Create(_ context.Context, req *pb.CreateRequest) (*pb.CreateResponse, error) {
	// Один вызов GetPatient: и FK-проверка, и источник адреса для уведомления.
	patient, err := s.pat.Get(context.Background(), &patpb.GetRequest{Id: req.GetPatientId()})
	if err != nil {
		return nil, fkError(err, "patient", req.GetPatientId())
	}
	if _, err := s.doc.Get(context.Background(), &docpb.GetRequest{Id: req.GetDoctorId()}); err != nil {
		return nil, fkError(err, "doctor", req.GetDoctorId())
	}

	id, err := s.repo.Create(&pb.Appointment{
		PatientId: req.GetPatientId(), DoctorId: req.GetDoctorId(),
		AppointmentDate: req.GetAppointmentDate(), Complaints: req.GetComplaints(), Diagnose: req.GetDiagnose()})
	if err != nil {
		return nil, status.Errorf(codes.Internal, "create failed: %v", err)
	}

	// Best-effort уведомление: горутина, ошибка не влияет на ответ клиенту.
	if patient.GetEmail() != "" {
		go func() {
			_, err := s.mail.SendEmail(context.Background(), &emailpb.SendEmailRequest{
				To:      patient.GetEmail(),
				Subject: "Приём назначен",
				Body:    fmt.Sprintf("Дата: %s. Жалобы: %s. Диагноз: %s", req.GetAppointmentDate(), req.GetComplaints(), req.GetDiagnose()),
			})
			if err != nil {
				log.Println("email rpc failed:", err)
			}
		}()
	} else {
		log.Println("уведомление пропущено: у пациента нет почты")
	}

	return &pb.CreateResponse{Id: id}, nil
}

func (s *Service) Get(_ context.Context, req *pb.GetRequest) (*pb.Appointment, error) {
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
	if err := s.validateRefs(req.GetPatientId(), req.GetDoctorId()); err != nil {
		return nil, err
	}
	err := s.repo.Update(&pb.Appointment{
		Id: req.GetId(), PatientId: req.GetPatientId(), DoctorId: req.GetDoctorId(),
		AppointmentDate: req.GetAppointmentDate(), Complaints: req.GetComplaints(), Diagnose: req.GetDiagnose()})
	return &pb.Empty{}, err
}

func (s *Service) Delete(_ context.Context, req *pb.DeleteRequest) (*pb.Empty, error) {
	return &pb.Empty{}, s.repo.Delete(req.GetId())
}

func main() {
	db, err := sql.Open("sqlite", "appointments.db")
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	_, err = db.Exec(`CREATE TABLE IF NOT EXISTS appointments (
		id               INTEGER PRIMARY KEY AUTOINCREMENT,
		patient_id       INTEGER NOT NULL,
		doctor_id        INTEGER NOT NULL,
		appointment_date TEXT NOT NULL DEFAULT '',
		complaints       TEXT NOT NULL DEFAULT '',
		diagnose         TEXT NOT NULL DEFAULT ''
	)`)
	if err != nil {
		log.Fatal(err)
	}

	connPat, err := grpc.NewClient("localhost:50055", grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		log.Fatal(err)
	}
	defer connPat.Close()
	connDoc, err := grpc.NewClient("localhost:50053", grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		log.Fatal(err)
	}
	defer connDoc.Close()
	connMail, err := grpc.NewClient("localhost:50060", grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		log.Fatal(err)
	}
	defer connMail.Close()

	lis, err := net.Listen("tcp", ":50056")
	if err != nil {
		log.Fatal(err)
	}
	srv := grpc.NewServer()
	pb.RegisterAppointmentsServiceServer(srv, &Service{
		repo: &Repository{db: db},
		pat:  patpb.NewPatientsServiceClient(connPat),
		doc:  docpb.NewDoctorsServiceClient(connDoc),
		mail: emailpb.NewEmailServiceClient(connMail),
	})
	log.Println("Appointments service listening on :50056")
	log.Fatal(srv.Serve(lis))
}