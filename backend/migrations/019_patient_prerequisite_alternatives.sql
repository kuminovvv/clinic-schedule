-- A patient may require any one of several selected relaxing procedures.
-- An empty array leaves the legacy effective/override fields in control.
ALTER TABLE day_plan_items
    ADD COLUMN prerequisite_alternative_ids TEXT[] NOT NULL DEFAULT '{}',
    ADD CONSTRAINT day_plan_items_alternatives_check CHECK (
        cardinality(prerequisite_alternative_ids) = 0 OR (
            cardinality(prerequisite_alternative_ids) >= 2
            AND prerequisite_procedure_id IS NULL
            AND NOT prerequisite_override_set
            AND prerequisite_override_id IS NULL
            AND array_position(prerequisite_alternative_ids, NULL) IS NULL
        )
    );
