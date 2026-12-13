ALTER TABLE import_files
    DROP CONSTRAINT import_files_status_check;

ALTER TABLE import_files
    ADD CONSTRAINT ck_import_files_status CHECK (
        status IN ('pending', 'processing', 'validated', 'created', 'skipped', 'error')
    );
