-- +goose Up
-- A rule was one list of conditions. It is now a list of groups, of which one
-- has to match. The old list becomes the only group.
UPDATE campaigns
SET rule = jsonb_build_object(
    'any_of', jsonb_build_array(jsonb_build_object('all_of', rule -> 'conditions')),
    'unsupported', rule -> 'unsupported'
)
WHERE rule ? 'conditions';

-- +goose Down
UPDATE campaigns
SET rule = jsonb_build_object(
    'conditions', rule -> 'any_of' -> 0 -> 'all_of',
    'unsupported', rule -> 'unsupported'
)
WHERE jsonb_array_length(rule -> 'any_of') = 1;
