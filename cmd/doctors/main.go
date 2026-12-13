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

	deppb "hospital/proto/departmentspb"
	pb "hospital/proto/doctorspb"
)

type Repository struct{ db *sql.DB }

func (r *Repository) Create(d *pb.Doctor) (int64, error) {
	res, err := r.db.Exec(
		"INSERT INTO doctors (department_id, fio, speciality, category, phone) VALUES (?, ?, ?, ?, ?)",
		d.DepartmentId, d.Fio, d.Speciality, d.Category, d.Phone)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (r *Repository) Get(id int64) (*pb.Doctor, error) {
	var d pb.Doctor
	err := r.db.QueryRow(
		"SELECT id, department_id, fio, speciality, category, phone FROM doctors WHERE id = ?", id).
		Scan(&d.Id, &d.DepartmentId, &d.Fio, &d.Speciality, &d.Category, &d.Phone)
	if err == sql.ErrNoRows {
		return nil, status.Errorf(codes.NotFound, "doctor not found")
	}
	return &d, err
}

func (r *Repository) GetAll() ([]*pb.Doctor, error) {
	rows, err := r.db.Query("SELECT id, department_id, fio, speciality, category, phone FROM doctors ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*pb.Doctor
	for rows.Next() {
		var d pb.Doctor
		if err := rows.Scan(&d.Id, &d.DepartmentId, &d.Fio, &d.Speciality, &d.Category, &d.Phone); err != nil {
			return nil, err
		}
		out = append(out, &d)
	}
	return out, rows.Err()
}

func (r *Repository) Update(d *pb.Doctor) error {
	res, err := r.db.Exec(
		"UPDATE doctors SET department_id=?, fio=?, speciality=?, category=?, phone=? WHERE id=?",
		d.DepartmentId, d.Fio, d.Speciality, d.Category, d.Phone, d.Id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return status.Errorf(codes.NotFound, "doctor not found")
	}
	return nil
}

func (r *Repository) Delete(id int64) error {
	res, err := r.db.Exec("DELETE FROM doctors WHERE id=?", id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return status.Errorf(codes.NotFound, "doctor not found")
	}
	return nil
}

type Service struct {
	pb.UnimplementedDoctorsServiceServer
	repo *Repository
	dep  deppb.DepartmentsServiceClient
}

// FK-проверка с переводом ошибок между сервисами:
// их NotFound  → наш InvalidArgument (плохой ВХОД клиента);
// их Unavailable → пробрасываем как есть (не врём, что отделения нет, когда сервис просто лёж).
func (s *Service) validateDepartment(id int64) error {
	_, err := s.dep.Get(context.Background(), &deppb.GetRequest{Id: id})
	if err == nil {
		return nil
	}
	if st, ok := status.FromError(err); ok && st.Code() == codes.NotFound {
		return status.Errorf(codes.InvalidArgument, "department %d not found", id)
	}
	return err
}

func (s *Service) Create(_ context.Context, req *pb.CreateRequest) (*pb.CreateResponse, error) {
	if err := s.validateDepartment(req.GetDepartmentId()); err != nil {
		return nil, err
	}
	id, err := s.repo.Create(&pb.Doctor{
		DepartmentId: req.GetDepartmentId(), Fio: req.GetFio(),
		Speciality: req.GetSpeciality(), Category: req.GetCategory(), Phone: req.GetPhone()})
	if err != nil {
		return nil, status.Errorf(codes.Internal, "create failed: %v", err)
	}
	return &pb.CreateResponse{Id: id}, nil
}

func (s *Service) Get(_ context.Context, req *pb.GetRequest) (*pb.Doctor, error) {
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
	if err := s.validateDepartment(req.GetDepartmentId()); err != nil {
		return nil, err
	}
	err := s.repo.Update(&pb.Doctor{
		Id: req.GetId(), DepartmentId: req.GetDepartmentId(), Fio: req.GetFio(),
		Speciality: req.GetSpeciality(), Category: req.GetCategory(), Phone: req.GetPhone()})
	return &pb.Empty{}, err
}

func (s *Service) Delete(_ context.Context, req *pb.DeleteRequest) (*pb.Empty, error) {
	return &pb.Empty{}, s.repo.Delete(req.GetId())
}

func main() {
	db, err := sql.Open("sqlite", "doctors.db")
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	_, err = db.Exec(`CREATE TABLE IF NOT EXISTS doctors (
		id            INTEGER PRIMARY KEY AUTOINCREMENT,
		department_id INTEGER NOT NULL,
		fio           TEXT NOT NULL,
		speciality    TEXT NOT NULL DEFAULT '',
		category      TEXT NOT NULL DEFAULT '',
		phone         TEXT NOT NULL DEFAULT ''
	)`)
	if err != nil {
		log.Fatal(err)
	}

	// Клиент к сервису отделений: ленивый, соединение при первом вызове
	conn, err := grpc.NewClient("localhost:50052", grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		log.Fatal(err)
	}
	defer conn.Close()

	lis, err := net.Listen("tcp", ":50053")
	if err != nil {
		log.Fatal(err)
	}
	srv := grpc.NewServer()
	pb.RegisterDoctorsServiceServer(srv, &Service{
		repo: &Repository{db: db},
		dep:  deppb.NewDepartmentsServiceClient(conn),
	})
	log.Println("Doctors service listening on :50053")
	log.Fatal(srv.Serve(lis))
}
