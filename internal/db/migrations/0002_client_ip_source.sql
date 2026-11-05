INSERT INTO settings (key, value) VALUES ('client_ip_source', 'REMOTE_ADDR')
ON CONFLICT (key) DO NOTHING;
