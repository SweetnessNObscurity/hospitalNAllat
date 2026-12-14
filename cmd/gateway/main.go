package main

import (
	"context"
	"log"
	"strconv"
	"strings"

	"github.com/gofiber/fiber/v3"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"

	apppb "hospital/proto/appointmentspb"
	authpb "hospital/proto/authpb"
	deppb "hospital/proto/departmentspb"
	docpb "hospital/proto/doctorspb"
	cardpb "hospital/proto/medcardspb"
	medpb "hospital/proto/medicationspb"
	patpb "hospital/proto/patientspb"
	prespb "hospital/proto/prescriptionspb"
	wardpb "hospital/proto/wardspb"
)

type Gateway struct {
	auth authpb.AuthServiceClient
	dep  deppb.DepartmentsServiceClient
	doc  docpb.DoctorsServiceClient
	ward wardpb.WardsServiceClient
	pat  patpb.PatientsServiceClient
	app  apppb.AppointmentsServiceClient
	card cardpb.MedCardsServiceClient
	med  medpb.MedicationsServiceClient
	pres prespb.PrescriptionsServiceClient
}

func clientConn(addr string) *grpc.ClientConn {
	conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		log.Fatal(err)
	}
	return conn
}

func httpErr(c fiber.Ctx, err error) error {
	msg := err.Error()
	switch status.Code(err) {
	case codes.NotFound:
		return c.Status(404).JSON(fiber.Map{"error": msg})
	case codes.InvalidArgument:
		return c.Status(400).JSON(fiber.Map{"error": msg})
	case codes.AlreadyExists:
		return c.Status(409).JSON(fiber.Map{"error": msg})
	case codes.Unauthenticated:
		return c.Status(401).JSON(fiber.Map{"error": msg})
	case codes.Unavailable:
		return c.Status(503).JSON(fiber.Map{"error": "service unavailable"})
	default:
		return c.Status(500).JSON(fiber.Map{"error": msg})
	}
}

func badRequest(c fiber.Ctx, err error) error {
	return c.Status(400).JSON(fiber.Map{"error": err.Error()})
}

func paramID(c fiber.Ctx) (int64, error) {
	id, err := strconv.Atoi(c.Params("id"))
	return int64(id), err
}

func (g *Gateway) requireToken() fiber.Handler {
	return func(c fiber.Ctx) error {
		token, ok := strings.CutPrefix(c.Get("Authorization"), "Bearer ")
		if !ok {
			return c.Status(401).JSON(fiber.Map{"error": "missing bearer token"})
		}
		resp, err := g.auth.ValidateToken(context.Background(), &authpb.ValidateTokenRequest{Token: token})
		if err != nil {
			return httpErr(c, err)
		}
		if !resp.GetValid() {
			return c.Status(401).JSON(fiber.Map{"error": "invalid or expired token"})
		}
		c.Locals("user_id", resp.GetUserId())
		c.Locals("user_name", resp.GetName())
		return c.Next()
	}
}

func (g *Gateway) routes(app *fiber.App) {
	// --- Auth ---
	app.Post("/register", func(c fiber.Ctx) error {
		var req authpb.RegisterRequest
		if err := c.Bind().Body(&req); err != nil {
			return badRequest(c, err)
		}
		resp, err := g.auth.Register(context.Background(), &req)
		if err != nil {
			return httpErr(c, err)
		}
		return c.Status(201).JSON(fiber.Map{"user_id": resp.GetUserId()})
	})
	app.Post("/login", func(c fiber.Ctx) error {
		var req authpb.LoginRequest
		if err := c.Bind().Body(&req); err != nil {
			return badRequest(c, err)
		}
		resp, err := g.auth.Login(context.Background(), &req)
		if err != nil {
			return httpErr(c, err)
		}
		return c.JSON(fiber.Map{"token": resp.GetToken()})
	})

	// --- Departments ---
	app.Post("/departments", g.requireToken(), func(c fiber.Ctx) error {
		var req deppb.CreateRequest
		if err := c.Bind().Body(&req); err != nil {
			return badRequest(c, err)
		}
		resp, err := g.dep.Create(context.Background(), &req)
		if err != nil {
			return httpErr(c, err)
		}
		return c.Status(201).JSON(fiber.Map{"id": resp.GetId()})
	})
	app.Get("/departments", func(c fiber.Ctx) error {
		resp, err := g.dep.GetAll(context.Background(), &deppb.GetAllRequest{})
		if err != nil {
			return httpErr(c, err)
		}
		return c.JSON(resp.GetItems())
	})
	app.Get("/departments/:id", func(c fiber.Ctx) error {
		id, err := paramID(c)
		if err != nil {
			return badRequest(c, err)
		}
		item, err := g.dep.Get(context.Background(), &deppb.GetRequest{Id: id})
		if err != nil {
			return httpErr(c, err)
		}
		return c.JSON(item)
	})
	app.Put("/departments/:id", g.requireToken(), func(c fiber.Ctx) error {
		id, err := paramID(c)
		if err != nil {
			return badRequest(c, err)
		}
		var req deppb.UpdateRequest
		if err := c.Bind().Body(&req); err != nil {
			return badRequest(c, err)
		}
		req.Id = id
		if _, err := g.dep.Update(context.Background(), &req); err != nil {
			return httpErr(c, err)
		}
		return c.SendStatus(204)
	})
	app.Delete("/departments/:id", g.requireToken(), func(c fiber.Ctx) error {
		id, err := paramID(c)
		if err != nil {
			return badRequest(c, err)
		}
		if _, err := g.dep.Delete(context.Background(), &deppb.DeleteRequest{Id: id}); err != nil {
			return httpErr(c, err)
		}
		return c.SendStatus(204)
	})

	// --- Doctors ---
	app.Post("/doctors", g.requireToken(), func(c fiber.Ctx) error {
		var req docpb.CreateRequest
		if err := c.Bind().Body(&req); err != nil {
			return badRequest(c, err)
		}
		resp, err := g.doc.Create(context.Background(), &req)
		if err != nil {
			return httpErr(c, err)
		}
		return c.Status(201).JSON(fiber.Map{"id": resp.GetId()})
	})
	app.Get("/doctors", func(c fiber.Ctx) error {
		resp, err := g.doc.GetAll(context.Background(), &docpb.GetAllRequest{})
		if err != nil {
			return httpErr(c, err)
		}
		return c.JSON(resp.GetItems())
	})
	app.Get("/doctors/:id", func(c fiber.Ctx) error {
		id, err := paramID(c)
		if err != nil {
			return badRequest(c, err)
		}
		item, err := g.doc.Get(context.Background(), &docpb.GetRequest{Id: id})
		if err != nil {
			return httpErr(c, err)
		}
		return c.JSON(item)
	})
	app.Put("/doctors/:id", g.requireToken(), func(c fiber.Ctx) error {
		id, err := paramID(c)
		if err != nil {
			return badRequest(c, err)
		}
		var req docpb.UpdateRequest
		if err := c.Bind().Body(&req); err != nil {
			return badRequest(c, err)
		}
		req.Id = id
		if _, err := g.doc.Update(context.Background(), &req); err != nil {
			return httpErr(c, err)
		}
		return c.SendStatus(204)
	})
	app.Delete("/doctors/:id", g.requireToken(), func(c fiber.Ctx) error {
		id, err := paramID(c)
		if err != nil {
			return badRequest(c, err)
		}
		if _, err := g.doc.Delete(context.Background(), &docpb.DeleteRequest{Id: id}); err != nil {
			return httpErr(c, err)
		}
		return c.SendStatus(204)
	})

	// --- Wards ---
	app.Post("/wards", g.requireToken(), func(c fiber.Ctx) error {
		var req wardpb.CreateRequest
		if err := c.Bind().Body(&req); err != nil {
			return badRequest(c, err)
		}
		resp, err := g.ward.Create(context.Background(), &req)
		if err != nil {
			return httpErr(c, err)
		}
		return c.Status(201).JSON(fiber.Map{"id": resp.GetId()})
	})
	app.Get("/wards", func(c fiber.Ctx) error {
		resp, err := g.ward.GetAll(context.Background(), &wardpb.GetAllRequest{})
		if err != nil {
			return httpErr(c, err)
		}
		return c.JSON(resp.GetItems())
	})
	app.Get("/wards/:id", func(c fiber.Ctx) error {
		id, err := paramID(c)
		if err != nil {
			return badRequest(c, err)
		}
		item, err := g.ward.Get(context.Background(), &wardpb.GetRequest{Id: id})
		if err != nil {
			return httpErr(c, err)
		}
		return c.JSON(item)
	})
	app.Put("/wards/:id", g.requireToken(), func(c fiber.Ctx) error {
		id, err := paramID(c)
		if err != nil {
			return badRequest(c, err)
		}
		var req wardpb.UpdateRequest
		if err := c.Bind().Body(&req); err != nil {
			return badRequest(c, err)
		}
		req.Id = id
		if _, err := g.ward.Update(context.Background(), &req); err != nil {
			return httpErr(c, err)
		}
		return c.SendStatus(204)
	})
	app.Delete("/wards/:id", g.requireToken(), func(c fiber.Ctx) error {
		id, err := paramID(c)
		if err != nil {
			return badRequest(c, err)
		}
		if _, err := g.ward.Delete(context.Background(), &wardpb.DeleteRequest{Id: id}); err != nil {
			return httpErr(c, err)
		}
		return c.SendStatus(204)
	})

	// --- Patients ---
	app.Post("/patients", g.requireToken(), func(c fiber.Ctx) error {
		var req patpb.CreateRequest
		if err := c.Bind().Body(&req); err != nil {
			return badRequest(c, err)
		}
		resp, err := g.pat.Create(context.Background(), &req)
		if err != nil {
			return httpErr(c, err)
		}
		return c.Status(201).JSON(fiber.Map{"id": resp.GetId()})
	})
	app.Get("/patients", func(c fiber.Ctx) error {
		resp, err := g.pat.GetAll(context.Background(), &patpb.GetAllRequest{})
		if err != nil {
			return httpErr(c, err)
		}
		return c.JSON(resp.GetItems())
	})
	app.Get("/patients/:id", func(c fiber.Ctx) error {
		id, err := paramID(c)
		if err != nil {
			return badRequest(c, err)
		}
		item, err := g.pat.Get(context.Background(), &patpb.GetRequest{Id: id})
		if err != nil {
			return httpErr(c, err)
		}
		return c.JSON(item)
	})
	app.Put("/patients/:id", g.requireToken(), func(c fiber.Ctx) error {
		id, err := paramID(c)
		if err != nil {
			return badRequest(c, err)
		}
		var req patpb.UpdateRequest
		if err := c.Bind().Body(&req); err != nil {
			return badRequest(c, err)
		}
		req.Id = id
		if _, err := g.pat.Update(context.Background(), &req); err != nil {
			return httpErr(c, err)
		}
		return c.SendStatus(204)
	})
	app.Delete("/patients/:id", g.requireToken(), func(c fiber.Ctx) error {
		id, err := paramID(c)
		if err != nil {
			return badRequest(c, err)
		}
		if _, err := g.pat.Delete(context.Background(), &patpb.DeleteRequest{Id: id}); err != nil {
			return httpErr(c, err)
		}
		return c.SendStatus(204)
	})

	// --- Appointments ---
	app.Post("/appointments", g.requireToken(), func(c fiber.Ctx) error {
		var req apppb.CreateRequest
		if err := c.Bind().Body(&req); err != nil {
			return badRequest(c, err)
		}
		resp, err := g.app.Create(context.Background(), &req)
		if err != nil {
			return httpErr(c, err)
		}
		return c.Status(201).JSON(fiber.Map{"id": resp.GetId()})
	})
	app.Get("/appointments", func(c fiber.Ctx) error {
		resp, err := g.app.GetAll(context.Background(), &apppb.GetAllRequest{})
		if err != nil {
			return httpErr(c, err)
		}
		return c.JSON(resp.GetItems())
	})
	app.Get("/appointments/:id", func(c fiber.Ctx) error {
		id, err := paramID(c)
		if err != nil {
			return badRequest(c, err)
		}
		item, err := g.app.Get(context.Background(), &apppb.GetRequest{Id: id})
		if err != nil {
			return httpErr(c, err)
		}
		return c.JSON(item)
	})
	app.Put("/appointments/:id", g.requireToken(), func(c fiber.Ctx) error {
		id, err := paramID(c)
		if err != nil {
			return badRequest(c, err)
		}
		var req apppb.UpdateRequest
		if err := c.Bind().Body(&req); err != nil {
			return badRequest(c, err)
		}
		req.Id = id
		if _, err := g.app.Update(context.Background(), &req); err != nil {
			return httpErr(c, err)
		}
		return c.SendStatus(204)
	})
	app.Delete("/appointments/:id", g.requireToken(), func(c fiber.Ctx) error {
		id, err := paramID(c)
		if err != nil {
			return badRequest(c, err)
		}
		if _, err := g.app.Delete(context.Background(), &apppb.DeleteRequest{Id: id}); err != nil {
			return httpErr(c, err)
		}
		return c.SendStatus(204)
	})

	// --- MedCards ---
	app.Post("/medcards", g.requireToken(), func(c fiber.Ctx) error {
		var req cardpb.CreateRequest
		if err := c.Bind().Body(&req); err != nil {
			return badRequest(c, err)
		}
		resp, err := g.card.Create(context.Background(), &req)
		if err != nil {
			return httpErr(c, err)
		}
		return c.Status(201).JSON(fiber.Map{"id": resp.GetId()})
	})
	app.Get("/medcards", func(c fiber.Ctx) error {
		resp, err := g.card.GetAll(context.Background(), &cardpb.GetAllRequest{})
		if err != nil {
			return httpErr(c, err)
		}
		return c.JSON(resp.GetItems())
	})
	app.Get("/medcards/:id", func(c fiber.Ctx) error {
		id, err := paramID(c)
		if err != nil {
			return badRequest(c, err)
		}
		item, err := g.card.Get(context.Background(), &cardpb.GetRequest{Id: id})
		if err != nil {
			return httpErr(c, err)
		}
		return c.JSON(item)
	})
	app.Put("/medcards/:id", g.requireToken(), func(c fiber.Ctx) error {
		id, err := paramID(c)
		if err != nil {
			return badRequest(c, err)
		}
		var req cardpb.UpdateRequest
		if err := c.Bind().Body(&req); err != nil {
			return badRequest(c, err)
		}
		req.Id = id
		if _, err := g.card.Update(context.Background(), &req); err != nil {
			return httpErr(c, err)
		}
		return c.SendStatus(204)
	})
	app.Delete("/medcards/:id", g.requireToken(), func(c fiber.Ctx) error {
		id, err := paramID(c)
		if err != nil {
			return badRequest(c, err)
		}
		if _, err := g.card.Delete(context.Background(), &cardpb.DeleteRequest{Id: id}); err != nil {
			return httpErr(c, err)
		}
		return c.SendStatus(204)
	})

	// --- Medications ---
	app.Post("/medications", g.requireToken(), func(c fiber.Ctx) error {
		var req medpb.CreateRequest
		if err := c.Bind().Body(&req); err != nil {
			return badRequest(c, err)
		}
		resp, err := g.med.Create(context.Background(), &req)
		if err != nil {
			return httpErr(c, err)
		}
		return c.Status(201).JSON(fiber.Map{"id": resp.GetId()})
	})
	app.Get("/medications", func(c fiber.Ctx) error {
		resp, err := g.med.GetAll(context.Background(), &medpb.GetAllRequest{})
		if err != nil {
			return httpErr(c, err)
		}
		return c.JSON(resp.GetItems())
	})
	app.Get("/medications/:id", func(c fiber.Ctx) error {
		id, err := paramID(c)
		if err != nil {
			return badRequest(c, err)
		}
		item, err := g.med.Get(context.Background(), &medpb.GetRequest{Id: id})
		if err != nil {
			return httpErr(c, err)
		}
		return c.JSON(item)
	})
	app.Put("/medications/:id", g.requireToken(), func(c fiber.Ctx) error {
		id, err := paramID(c)
		if err != nil {
			return badRequest(c, err)
		}
		var req medpb.UpdateRequest
		if err := c.Bind().Body(&req); err != nil {
			return badRequest(c, err)
		}
		req.Id = id
		if _, err := g.med.Update(context.Background(), &req); err != nil {
			return httpErr(c, err)
		}
		return c.SendStatus(204)
	})
	app.Delete("/medications/:id", g.requireToken(), func(c fiber.Ctx) error {
		id, err := paramID(c)
		if err != nil {
			return badRequest(c, err)
		}
		if _, err := g.med.Delete(context.Background(), &medpb.DeleteRequest{Id: id}); err != nil {
			return httpErr(c, err)
		}
		return c.SendStatus(204)
	})

	// --- Prescriptions ---
	app.Post("/prescriptions", g.requireToken(), func(c fiber.Ctx) error {
		var req prespb.CreateRequest
		if err := c.Bind().Body(&req); err != nil {
			return badRequest(c, err)
		}
		resp, err := g.pres.Create(context.Background(), &req)
		if err != nil {
			return httpErr(c, err)
		}
		return c.Status(201).JSON(fiber.Map{"id": resp.GetId()})
	})
	app.Get("/prescriptions", func(c fiber.Ctx) error {
		resp, err := g.pres.GetAll(context.Background(), &prespb.GetAllRequest{})
		if err != nil {
			return httpErr(c, err)
		}
		return c.JSON(resp.GetItems())
	})
	app.Get("/prescriptions/:id", func(c fiber.Ctx) error {
		id, err := paramID(c)
		if err != nil {
			return badRequest(c, err)
		}
		item, err := g.pres.Get(context.Background(), &prespb.GetRequest{Id: id})
		if err != nil {
			return httpErr(c, err)
		}
		return c.JSON(item)
	})
	app.Put("/prescriptions/:id", g.requireToken(), func(c fiber.Ctx) error {
		id, err := paramID(c)
		if err != nil {
			return badRequest(c, err)
		}
		var req prespb.UpdateRequest
		if err := c.Bind().Body(&req); err != nil {
			return badRequest(c, err)
		}
		req.Id = id
		if _, err := g.pres.Update(context.Background(), &req); err != nil {
			return httpErr(c, err)
		}
		return c.SendStatus(204)
	})
	app.Delete("/prescriptions/:id", g.requireToken(), func(c fiber.Ctx) error {
		id, err := paramID(c)
		if err != nil {
			return badRequest(c, err)
		}
		if _, err := g.pres.Delete(context.Background(), &prespb.DeleteRequest{Id: id}); err != nil {
			return httpErr(c, err)
		}
		return c.SendStatus(204)
	})

	// --- НОВЫЕ СОСТАВНЫЕ ЭНДПОИНТЫ ---

	// 1. Полная информация о назначении (JOIN 4 таблиц)
	app.Get("/prescriptions/:id/full", func(c fiber.Ctx) error {
		id, err := paramID(c)
		if err != nil {
			return badRequest(c, err)
		}
		// Получаем само назначение
		presc, err := g.pres.Get(context.Background(), &prespb.GetRequest{Id: id})
		if err != nil {
			return httpErr(c, err)
		}
		// Собираем связанные данные (если чего-то нет — возвращаем null, но не ошибку, т.к. это отчёт)
		appItem, _ := g.app.Get(context.Background(), &apppb.GetRequest{Id: presc.AppointmentId})
		medItem, _ := g.med.Get(context.Background(), &medpb.GetRequest{Id: presc.MedicationId})
		cardItem, _ := g.card.Get(context.Background(), &cardpb.GetRequest{Id: presc.MedcardId})

		return c.JSON(fiber.Map{
			"prescription": presc,
			"appointment":  appItem,
			"medication":   medItem,
			"medcard":      cardItem,
		})
	})

	// 2. Отчёт по занятости палат (Агрегация Wards + Patients)
	app.Get("/reports/wards-occupancy", func(c fiber.Ctx) error {
		wardsResp, err := g.ward.GetAll(context.Background(), &wardpb.GetAllRequest{})
		if err != nil {
			return httpErr(c, err)
		}
		patientsResp, err := g.pat.GetAll(context.Background(), &patpb.GetAllRequest{})
		if err != nil {
			return httpErr(c, err)
		}

		// Считаем пациентов по каждой палате
		counts := make(map[int64]int)
		for _, p := range patientsResp.Items {
			counts[p.WardId]++
		}

		// Формируем ответ
		var result []fiber.Map
		for _, w := range wardsResp.Items {
			occupied := counts[w.Id]
			result = append(result, fiber.Map{
				"ward_id":  w.Id,
				"room":     w.RoomNumber,
				"capacity": w.Capacity,
				"occupied": occupied,
				"free":     w.Capacity - int64(occupied),
			})
		}
		return c.JSON(result)
	})
}

func main() {
	g := &Gateway{
		auth: authpb.NewAuthServiceClient(clientConn("localhost:50051")),
		dep:  deppb.NewDepartmentsServiceClient(clientConn("localhost:50052")),
		doc:  docpb.NewDoctorsServiceClient(clientConn("localhost:50053")),
		ward: wardpb.NewWardsServiceClient(clientConn("localhost:50054")),
		pat:  patpb.NewPatientsServiceClient(clientConn("localhost:50055")),
		app:  apppb.NewAppointmentsServiceClient(clientConn("localhost:50056")),
		card: cardpb.NewMedCardsServiceClient(clientConn("localhost:50057")),
		med:  medpb.NewMedicationsServiceClient(clientConn("localhost:50058")),
		pres: prespb.NewPrescriptionsServiceClient(clientConn("localhost:50059")),
	}
	app := fiber.New()
	g.routes(app)
	log.Println("Gateway listening on :3000")
	log.Fatal(app.Listen(":3000"))
}
