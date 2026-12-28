-- +goose Up
-- Populationから届いた、今の人口の複製。景観の段階を決める。街全体で1行だけ持つ
CREATE TABLE population (
    single     boolean PRIMARY KEY DEFAULT true CHECK (single),
    population bigint  NOT NULL CHECK (population >= 0),
    version    bigint  NOT NULL
);

-- +goose Down
DROP TABLE population;
