-- Hari sekolah: rentang semester, hari kerja, bukan hari libur (5.3).
CREATE OR REPLACE FUNCTION school_days(p_school_id uuid, p_from date, p_to date)
RETURNS TABLE (school_date date, sem_id uuid) AS $$
    SELECT d::date, sm.id
    FROM generate_series(p_from, p_to, interval '1 day') AS d
    JOIN semesters sm
         ON sm.school_id = p_school_id
        AND d::date BETWEEN sm.start_date AND sm.end_date
    JOIN attendance_settings s ON s.school_id = p_school_id
    WHERE extract(isodow FROM d)::smallint = ANY (s.work_days)
      AND NOT EXISTS (
          SELECT 1 FROM school_holidays h
          WHERE h.school_id = p_school_id
            AND d::date BETWEEN h.start_date AND h.end_date
      );
$$ LANGUAGE sql STABLE;
