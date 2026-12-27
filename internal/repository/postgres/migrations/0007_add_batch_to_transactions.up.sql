ALTER TABLE transactions
    ADD COLUMN batch_id uuid REFERENCES transaction_batches(id),
    ADD COLUMN batch_index smallint,
    ADD CONSTRAINT transactions_batch_index_unique UNIQUE (batch_id, batch_index),
    ADD CONSTRAINT transactions_batch_fields_paired CHECK ((batch_id IS NULL) = (batch_index IS NULL)),
    ADD CONSTRAINT transactions_batch_index_range CHECK (batch_index BETWEEN 0 AND 99);
