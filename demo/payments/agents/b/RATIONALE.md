Use the database's unique constraint as the lock: insert the key first, charge second. Concurrent duplicates lose the insert and get 409 Conflict.
