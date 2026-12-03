// Package repository хранит данные Гофермарта в PostgreSQL.
package repository

import (
	"database/sql"
	"errors"

	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/database/postgres"
	_ "github.com/golang-migrate/migrate/v4/source/file"
	_ "github.com/jackc/pgx/v5/stdlib"
	"go.uber.org/zap"
)

// DBStorage выполняет операции сервиса через пул соединений PostgreSQL.
type DBStorage struct {
	connection *sql.DB
	log        *zap.SugaredLogger
}

// Close закрывает пул соединений.
func (s *DBStorage) Close() error {
	return s.connection.Close()
}

// Migrate применяет новые миграции из каталога migrations в текущей рабочей директории.
func (s *DBStorage) Migrate(db *sql.DB) error {
	driver, err := postgres.WithInstance(db, &postgres.Config{})
	if err != nil {
		return err
	}
	m, err := migrate.NewWithDatabaseInstance(
		"file://migrations",
		"postgres",
		driver,
	)
	if err != nil {
		return err
	}
	if err := m.Up(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		return err
	}
	return nil
}

// NewDBStorage проверяет подключение к PostgreSQL и применяет миграции.
func NewDBStorage(dsn string, log *zap.SugaredLogger) (*DBStorage, error) {
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		return nil, err
	}
	if err := db.Ping(); err != nil {
		_ = db.Close()
		return nil, err
	}
	var s = &DBStorage{
		connection: db,
		log:        log,
	}
	err = s.Migrate(db)
	return s, err
}
