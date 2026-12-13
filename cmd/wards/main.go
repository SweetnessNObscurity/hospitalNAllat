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
	pb "hospital/proto/wardspb"
)

type Repository struct{ db *sql.DB }

func (r *Repository) Create(w *pb.Ward) (int64, error) {
	res, err := r.db.Exec(
		"INSERT INTO wards (department_id, room_number, capacity, type) VALUES (?, ?, ?, ?)",
		w.DepartmentId, w.RoomNumber, w.Capacity, w.Type)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (r *Repository) Get(id int64) (*pb.Ward, error) {
	var w pb.Ward
	err := r.db.QueryRow(
		"SELECT id, department_id, room_number, capacity, type FROM wards WHERE id = ?", id).
		Scan(&w.Id, &w.DepartmentId, &w.RoomNumber, &w.Capacity, &w.Type)
	if err == sql.ErrNoRows {
		return nil, status.Errorf(codes.NotFound, "ward not found")
	}
	return &w, err
}

func (r *Repository) GetAll() ([]*pb.Ward, error) {
	rows, err := r.db.Query("SELECT id, department_id, room_number, capacity, type FROM wards ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*pb.Ward
	for rows.Next() {
		var w pb.Ward
		if err := rows.Scan(&w.Id, &w.DepartmentId, &w.RoomNumber, &w.Capacity, &w.Type); err != nil {
			return nil, err
		}
		out = append(out, &w)
	}
	return out, rows.Err()
}

func (r *Repository) Update(w *pb.Ward) error {
	res, err := r.db.Exec(
		"UPDATE wards SET department_id=?, room_number=?, capacity=?, type=? WHERE id=?",
		w.DepartmentId, w.RoomNumber, w.Capacity, w.Type, w.Id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return status.Errorf(codes.NotFound, "ward not found")
	}
	return nil
}

func (r *Repository) Delete(id int64) error {
	res, err := r.db.Exec("DELETE FROM wards WHERE id=?", id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return status.Errorf(codes.NotFound, "ward not found")
	}
	return nil
}

type Service struct {
	pb.UnimplementedWardsServiceServer
	repo *Repository
	dep  deppb.DepartmentsServiceClient
}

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
	id, err := s.repo.Create(&pb.Ward{
		DepartmentId: req.GetDepartmentId(), RoomNumber: req.GetRoomNumber(),
		Capacity: req.GetCapacity(), Type: req.GetType()})
	if err != nil {
		return nil, status.Errorf(codes.Internal, "create failed: %v", err)
	}
	return &pb.CreateResponse{Id: id}, nil
}

func (s *Service) Get(_ context.Context, req *pb.GetRequest) (*pb.Ward, error) {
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
	err := s.repo.Update(&pb.Ward{
		Id: req.GetId(), DepartmentId: req.GetDepartmentId(), RoomNumber: req.GetRoomNumber(),
		Capacity: req.GetCapacity(), Type: req.GetType()})
	return &pb.Empty{}, err
}

func (s *Service) Delete(_ context.Context, req *pb.DeleteRequest) (*pb.Empty, error) {
	return &pb.Empty{}, s.repo.Delete(req.GetId())
}

func main() {
	db, err := sql.Open("sqlite", "wards.db")
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	_, err = db.Exec(`CREATE TABLE IF NOT EXISTS wards (
		id            INTEGER PRIMARY KEY AUTOINCREMENT,
		department_id INTEGER NOT NULL,
		room_number   TEXT NOT NULL,
		capacity      INTEGER NOT NULL DEFAULT 1,
		type          TEXT NOT NULL DEFAULT ''
	)`)
	if err != nil {
		log.Fatal(err)
	}

	conn, err := grpc.NewClient("localhost:50052", grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		log.Fatal(err)
	}
	defer conn.Close()

	lis, err := net.Listen("tcp", ":50054")
	if err != nil {
		log.Fatal(err)
	}
	srv := grpc.NewServer()
	pb.RegisterWardsServiceServer(srv, &Service{
		repo: &Repository{db: db},
		dep:  deppb.NewDepartmentsServiceClient(conn),
	})
	log.Println("Wards service listening on :50054")
	log.Fatal(srv.Serve(lis))
}