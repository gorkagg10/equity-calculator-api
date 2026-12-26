package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"
	chimw "github.com/go-chi/chi/v5/middleware"

	"github.com/gorkagg10/equity-calculator-api/internal/config"
	"github.com/gorkagg10/equity-calculator-api/internal/http/handler"
	"github.com/gorkagg10/equity-calculator-api/internal/repository/http/yahoofinance"
	"github.com/gorkagg10/equity-calculator-api/internal/repository/postgres"
	"github.com/gorkagg10/equity-calculator-api/internal/service"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	conf, err := config.NewConfig()
	if err != nil {
		slog.ErrorContext(ctx, "loading config", slog.String("error", err.Error()))
		os.Exit(1)
	}

	pgClient, err := postgres.NewDatabaseClient(ctx, &conf.DatabaseConfig)
	if err != nil {
		slog.ErrorContext(ctx, "creating database client", slog.String("error", err.Error()))
		os.Exit(1)
	}

	err = postgres.Migrate(pgClient, conf.DatabaseConfig.Database, "migrations")
	if err != nil {
		slog.ErrorContext(ctx, "running database migrations", slog.String("error", err.Error()))
		os.Exit(1)
	}

	portfolioRepository := postgres.NewPortfolioRepository(pgClient)
	positionRepository := postgres.NewPositionRepository(pgClient)
	portfolioService := service.NewPortfolio(portfolioRepository, positionRepository)
	portfolioHandler := handler.NewPortfolio(portfolioService)

	assetRepository := postgres.NewAssetRepository(pgClient)
	assetDataRepository := yahoofinance.NewAssetDataRepository()
	fxRateRepository := postgres.NewFxRateRepository(pgClient)
	fxRateService := service.NewFxRate(fxRateRepository, assetDataRepository)

	assetService := service.NewAsset(assetRepository, assetDataRepository)
	assetHandler := handler.NewAsset(assetService)

	transactionRepository := postgres.NewTransactionRepository(pgClient)

	transactionService := service.NewTransaction(
		transactionRepository,
		portfolioRepository,
		assetRepository,
		positionRepository,
	)
	transactionHandler := handler.NewTransaction(transactionService)

	router := chi.NewRouter()
	router.Use(chimw.RequestID)
	router.Use(chimw.Recoverer)

	router.Route("/v1", func(r chi.Router) {
		r.Mount("/portfolios", portfolioHandler.Routes())
		r.Mount("/assets", assetHandler.Routes())
		r.Mount("/portfolios/{portfolioID}/transactions", transactionHandler.Routes())
	})

	srv := &http.Server{
		Addr:         ":8080",
		Handler:      router,
		ReadTimeout:  5 * time.Second,
		WriteTimeout: 10 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	if err = fxRateService.RefreshUSDToEUR(ctx); err != nil {
		slog.Error("refreshing conversion rate from USD to EUR", slog.String("error", err.Error()))
		os.Exit(1)
	}

	go refreshMarketData(ctx, 15*time.Minute, assetService, fxRateService)

	go func() {
		slog.Info("server starting", "port", "8080")
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("server failed", "error", err)
			os.Exit(1)
		}
	}()

	<-ctx.Done()

	err = shutdownServer(srv)
	if err != nil {
		slog.Error("graceful shutdown failed", slog.String("error", err.Error()))
		os.Exit(1)
	}
}

func refreshMarketData(ctx context.Context, interval time.Duration, assets *service.Asset, rates *service.FxRate) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for ctx.Err() == nil {
		if err := assets.UpdatePrices(ctx); err != nil && ctx.Err() == nil {
			slog.ErrorContext(ctx, "refreshing asset prices", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := rates.RefreshUSDToEUR(ctx); err != nil && ctx.Err() == nil {
				slog.ErrorContext(ctx, "refreshing conversion rate from USD to EUR", "error", err)
			}
		}
	}
}

func shutdownServer(srv *http.Server) error {
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := srv.Shutdown(shutdownCtx); err != nil {
		return err
	}

	return nil
}
