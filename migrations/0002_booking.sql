CREATE EXTENSION IF NOT EXISTS btree_gist;

CREATE TABLE rooms (
    id integer PRIMARY KEY CHECK (id > 0),
    capacity smallint NOT NULL CHECK (capacity BETWEEN 1 AND 4),
    type text NOT NULL CHECK (type <> ''),
    price integer NOT NULL CHECK (price > 0),
    UNIQUE (id, capacity)
);

-- Same room numbers and whole-ruble nightly rates as the offline catalogue.
INSERT INTO rooms (id, capacity, type, price) VALUES
    (101, 1, 'Эконом', 2800),
    (203, 2, 'Стандарт', 4200),
    (305, 2, 'Бизнес', 5400),
    (302, 3, 'Полулюкс', 6100),
    (204, 4, 'Семейный', 7200),
    (401, 2, 'Люкс', 8600),
    (402, 4, 'Апартаменты', 9900);

CREATE TABLE bookings (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id uuid NOT NULL REFERENCES users (id),
    room_id integer NOT NULL,
    capacity smallint NOT NULL,
    FOREIGN KEY (room_id, capacity) REFERENCES rooms (id, capacity) ON UPDATE CASCADE,
    guests smallint NOT NULL CHECK (guests BETWEEN 1 AND capacity),
    start_date date NOT NULL,
    end_date date NOT NULL,
    CHECK (end_date - start_date BETWEEN 1 AND 365),
    nightly_price integer NOT NULL CHECK (nightly_price > 0),
    total bigint GENERATED ALWAYS AS (nightly_price::bigint * (end_date - start_date)) STORED,
    status text NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'cancelled')),
    created_at timestamptz NOT NULL DEFAULT now(),
    idempotency_key text NOT NULL CHECK (octet_length(idempotency_key) BETWEEN 1 AND 128),
    UNIQUE (user_id, idempotency_key),
    CONSTRAINT bookings_no_overlap EXCLUDE USING gist (
        room_id WITH =,
        daterange(start_date, end_date, '[)') WITH &&
    ) WHERE (status = 'active')
);

CREATE INDEX bookings_user_history_idx ON bookings (user_id, created_at DESC, id DESC);
