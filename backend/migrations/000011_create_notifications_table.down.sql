-- Migration: 000011_create_notifications_table.down.sql

DROP TABLE IF EXISTS user_push_tokens CASCADE;
DROP TABLE IF EXISTS notifications CASCADE;
