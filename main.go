package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"
	_ "time/tzdata"

	_ "ruangku-backend/apidocs"
	"ruangku-backend/app/repository"
	"ruangku-backend/app/service"
	"ruangku-backend/config"
	"ruangku-backend/database"
	"ruangku-backend/helper"
	"ruangku-backend/queue"
	"ruangku-backend/route"
)

const shutdownTimeout = 10 * time.Second

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if err := cfg.ValidateAPI(); err != nil {
		return err
	}
	log.Printf("konfigurasi: mode=%s port=%d", cfg.Mode, cfg.AppPort)

	loc, err := time.LoadLocation(cfg.AppTimezone)
	if err != nil {
		return err
	}
	time.Local = loc

	if err := helper.ValidateJWTSecrets(cfg.JWTSecret, cfg.JWTRefreshSecret); err != nil {
		return err
	}
	jwtManager := helper.NewJWTManager(cfg.JWTSecret, time.Duration(cfg.JWTTTLMinutes)*time.Minute)
	refreshManager := helper.NewRefreshJWTManager(
		cfg.JWTRefreshSecret,
		time.Duration(cfg.JWTRefreshTTLHours)*time.Hour,
	)

	pool, err := database.NewPool(context.Background(), cfg.DBURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	mongoDB, err := database.NewMongo(
		context.Background(),
		cfg.MongoURI,
		cfg.MongoDB,
	)
	if err != nil {
		return err
	}

	producer := queue.NewProducer(queue.Config{
		RedisAddr: cfg.RedisAddr,
		RedisDB:   cfg.RedisDB,
		Queue:     queue.DefaultQueue,
	})
	defer producer.Close()

	txManager := repository.NewTxManager(pool)

	userRepo := repository.NewUserRepository(pool)
	roomRepo := repository.NewRoomRepository(pool)
	bookingRepo := repository.NewBookingRepository(pool)
	historyRepo := repository.NewHistoryRepository(pool)
	refreshRepo := repository.NewRefreshRepository(pool)
	notificationRepo, err := repository.NewNotificationRepository(mongoDB)
	if err != nil {
		return err
	}

	authService := service.NewAuthService(
		userRepo,
		jwtManager,
		service.WithRefreshIssuer(service.NewRefreshIssuer(refreshRepo, txManager, refreshManager)),
	)
	sessionService := service.NewSessionService(refreshRepo, refreshManager, jwtManager, userRepo, txManager)
	userService := service.NewUserService(userRepo)
	roomService := service.NewRoomService(roomRepo)
	bookingService := service.NewBookingService(bookingRepo, roomRepo, txManager, service.WithNotifier(producer))
	historyService := service.NewHistoryService(historyRepo)
	notificationService := service.NewNotificationService(notificationRepo)

	err = authService.EnsureAdmin(
		context.Background(),
		cfg.AdminName,
		cfg.AdminEmail,
		cfg.AdminPassword,
	)
	if err != nil {
		return err
	}

	app := config.NewApp()
	route.Register(app, route.Dependencies{
		Pool:         pool,
		JWT:          jwtManager,
		Auth:         authService,
		Session:      sessionService,
		User:         userService,
		Room:         roomService,
		Booking:      bookingService,
		History:      historyService,
		Notification: notificationService,
	})

	serverErr := make(chan error, 1)
	go func() {
		serverErr <- app.Listen(":" + strconv.Itoa(cfg.AppPort))
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)

	select {
	case err := <-serverErr:
		return err
	case <-stop:
		log.Println("menghentikan server...")
		return app.ShutdownWithTimeout(shutdownTimeout)
	}
}
