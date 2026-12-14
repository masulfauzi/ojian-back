ALTER TABLE menus
    DROP CONSTRAINT IF EXISTS menus_product_check,
    DROP COLUMN IF EXISTS product;
