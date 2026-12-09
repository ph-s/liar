// What a request body or a record is checked against, beside the schema/ files themselves.
// liar import wrote it; it is yours to edit.
//
// The validator resolves no $ref to a file it is not handed, so of(root) hands it root's
// schema and every file in root's entry of bundles.json, each found by its $id.

local files = {
  'ArticleAttributes.json': import '../schema/ArticleAttributes.json',
  'ArticleNew.json': import '../schema/ArticleNew.json',
  'ArticleResource.json': import '../schema/ArticleResource.json',
  'createArticleBody.json': import '../schema/createArticleBody.json',
  'updateArticleBody.json': import '../schema/updateArticleBody.json',
};
local bundles = import 'bundles.json';

local schemaValued = ['items', 'additionalProperties', 'not', 'contains', 'if', 'then', 'else', 'unevaluatedItems', 'unevaluatedProperties'];
local schemaListed = ['allOf', 'anyOf', 'oneOf', 'prefixItems'];
local schemaMapped = ['properties', 'patternProperties', '$defs', 'dependentSchemas'];

{
  of(root):: { '$ref': '#/$defs/' + root + '.json', '$defs': { [f]: files[f] for f in bundles[root] } },
  // schema with every field marked keyword neither required nor checked, at any depth. A
  // readOnly field is the server's, so a request body need not send one, and one it sends is
  // ignored; a writeOnly field is never served, so a record as it is served need not have one.
  // A field is marked where it is declared, or by the schema file it refers to.
  ignoring(schema, keyword)::
    local defs = std.get(schema, '$defs', {});
    local marked(s) =
      std.isObject(s)
      && (std.get(s, keyword) == true
          || '$ref' in s && std.isString(s['$ref']) && std.get(std.get(defs, s['$ref'], {}), keyword) == true);
    local walk(s) =
      if !std.isObject(s) then s
      else
        local props = std.get(s, 'properties', {});
        s
        + { [k]: walk(s[k]) for k in schemaValued if k in s }
        + { [k]: std.map(walk, s[k]) for k in schemaListed if k in s && std.isArray(s[k]) }
        + {
          [k]: { [n]: if k == 'properties' && marked(s[k][n]) then true else walk(s[k][n]) for n in std.objectFields(s[k]) }
          for k in schemaMapped
          if k in s && std.isObject(s[k])
        }
        + (if std.isArray(std.get(s, 'required')) then { required: [r for r in s.required if !marked(std.get(props, r))] } else {});
    walk(schema),
}
