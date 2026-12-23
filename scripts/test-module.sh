#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
mkdir -p tmp
dir=$(mktemp -d "$PWD/tmp/.generated.XXXXXX")
trap 'rm -rf "$dir"' EXIT
cp -r cmd internal migrations docs go.mod go.sum Makefile .codex scripts "$dir/"
cd "$dir"
make module name=products
cat >internal/server/module_test.go <<'GO'
package server
import ("fmt"; "testing")
func TestGeneratedCRUD(t *testing.T){
 f:=setup(t)
 f.register("first@example.org")
 f.register("second@example.org")
 f.login("first@example.org")
 first:=f.bearer
 f.request("GET","/v1/products?after=-1","",422)
 res:=f.request("POST","/v1/products",`{"name":"Sample"}`,200)
 if len(f.request("GET","/v1/products","",200)["records"].([]any))!=1{t.Fatal("missing owned record")}
 path:=fmt.Sprintf("/v1/products/%.0f",res["record"].(map[string]any)["id"])
 f.request("GET",path,"",200)
 f.request("PUT",path,`{"name":"Updated"}`,200)
 f.bearer=""
 f.login("second@example.org")
 if len(f.request("GET","/v1/products","",200)["records"].([]any))!=0{t.Fatal("cross-account listing")}
 f.request("GET",path,"",404)
 f.request("DELETE",path,"",404)
 f.bearer=first
 f.request("DELETE",path,"",200)
 f.request("GET",path,"",404)
}
GO
gofmt -w internal/server/module_test.go
make check
scripts/integration.sh -run 'TestGeneratedCRUD'
npx --yes @redocly/cli@2.98.0 lint --extends=minimal docs/openapi.yaml
