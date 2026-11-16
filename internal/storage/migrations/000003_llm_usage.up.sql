CREATE TABLE parser_svc.llm_usage (
    user_id UUID NOT NULL,
    day DATE NOT NULL,
    calls INTEGER NOT NULL DEFAULT 0,
    input_tokens BIGINT NOT NULL DEFAULT 0,
    output_tokens BIGINT NOT NULL DEFAULT 0,
    PRIMARY KEY (user_id, day)
);

-- Daily usage for cost reporting (sum tokens by model pricing outside SQL):
-- SELECT day, sum(calls), sum(input_tokens), sum(output_tokens)
-- FROM parser_svc.llm_usage GROUP BY day ORDER BY day DESC;
