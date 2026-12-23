// Command generator scaffolds an account-owned JSON resource.
package main

import (
	"fmt"
	"go/format"
	"go/token"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

func main() {
	if len(os.Args) != 2 {
		log.Fatal("usage: generator <module>")
	}
	if err := generate(".", os.Args[1]); err != nil {
		log.Fatal(err)
	}
}
func generate(root, name string) (result error) {
	if !regexp.MustCompile("^[a-z][a-z0-9]{1,35}$").MatchString(name) || token.Lookup(name).IsKeyword() {
		return fmt.Errorf("invalid module")
	}
	switch name {
	case "init", "main", "files", "healthcheck", "tokens", "users", "movies", "me", "organizations", "admin":
		return fmt.Errorf("reserved module")
	}
	spec := filepath.Join(root, "docs/openapi.yaml")
	b, err := os.ReadFile(spec)
	if err != nil {
		return err
	}
	if !strings.Contains(string(b), "\npaths:\n") || strings.Contains(string(b), "  /v1/"+name+":") {
		return fmt.Errorf("missing paths or duplicate route")
	}
	dir := filepath.Join(root, "internal", name)
	if err := os.Mkdir(dir, 0755); err != nil {
		return err
	}
	var created []string
	defer func() {
		if result != nil {
			for _, path := range created {
				_ = os.Remove(path)
			}
			_ = os.Remove(dir)
		}
	}()
	migrations := filepath.Join(root, "migrations")
	paths, err := filepath.Glob(filepath.Join(migrations, "*.up.sql"))
	if err != nil {
		return err
	}
	n := 0
	for _, p := range paths {
		prefix, _, _ := strings.Cut(filepath.Base(p), "_")
		v, e := strconv.Atoi(prefix)
		if e != nil {
			return e
		}
		n = max(n, v)
	}
	prefix := filepath.Join(migrations, fmt.Sprintf("%06d_%s", n+1, name))
	files := map[string]string{
		"model.go": `type Record struct{ID int64 ` + "`json:\"id\"`" + `;Name string ` + "`json:\"name\"`" + `}`,
		"validation.go": `import "strings"
func valid(name string)bool{return strings.TrimSpace(name)!=""&&len(name)<=255}`,
		"repository.go": `import("context";"database/sql")
type Store struct{DB *sql.DB}
func(s Store)list(ctx context.Context,owner,after int64)([]Record,error){
rows,err:=s.DB.QueryContext(ctx,"SELECT id,name FROM mod_NAME WHERE owner=$1 AND id>$2 ORDER BY id LIMIT 50",owner,after)
if err!=nil{return nil,err}
defer func(){_=rows.Close()}()
items:=[]Record{}
for rows.Next(){var item Record;if err=rows.Scan(&item.ID,&item.Name);err!=nil{return nil,err};items=append(items,item)}
return items,rows.Err()
}
func(s Store)run(ctx context.Context,owner,id int64,method,name string)(Record,error){
 var r Record
 var row *sql.Row
 switch method{
 case "POST":row=s.DB.QueryRowContext(ctx,"INSERT INTO mod_NAME(owner,name) VALUES($1,$2) RETURNING id,name",owner,name)
 case "PUT":row=s.DB.QueryRowContext(ctx,"UPDATE mod_NAME SET name=$3 WHERE owner=$1 AND id=$2 RETURNING id,name",owner,id,name)
 case "DELETE":row=s.DB.QueryRowContext(ctx,"DELETE FROM mod_NAME WHERE owner=$1 AND id=$2 RETURNING id,name",owner,id)
 default:row=s.DB.QueryRowContext(ctx,"SELECT id,name FROM mod_NAME WHERE owner=$1 AND id=$2",owner,id)
 }
 err:=row.Scan(&r.ID,&r.Name);return r,err
}`,
		"service.go": `import("context";"time";"errors")
var ErrInput=errors.New("invalid input")
func(s Store)List(ctx context.Context,owner,after int64)([]Record,error){
if owner<=0||after<0{return nil,ErrInput}
ctx,cancel:=context.WithTimeout(ctx,3*time.Second);defer cancel()
return s.list(ctx,owner,after)
}
func(s Store)Execute(ctx context.Context,owner,id int64,method,name string)(Record,error){
 if owner<=0||method!="POST"&&id<=0||(method=="POST"||method=="PUT")&&!valid(name){return Record{},ErrInput}
 ctx,cancel:=context.WithTimeout(ctx,3*time.Second);defer cancel()
 return s.run(ctx,owner,id,method,name)
}`,
		"service_test.go": `import "testing"
func TestValidation(t *testing.T){if valid(" ")||!valid("example"){t.Fatal("unexpected validation")}}`,
	}
	pathsToWrite := map[string]string{
		prefix + ".up.sql":   "CREATE TABLE mod_NAME(id bigserial PRIMARY KEY,owner bigint NOT NULL REFERENCES users ON DELETE CASCADE,name text NOT NULL); CREATE INDEX mod_NAME_owner ON mod_NAME(owner,id);",
		prefix + ".down.sql": "DROP TABLE mod_NAME;",
		filepath.Join(root, "internal/server", name+"_generated.go"): `package server
import("net/http";"strconv";"errors";"database/sql";resource "api.codepop.co.rs/internal/NAME";"github.com/julienschmidt/httprouter")
func init(){modules=append(modules,func(a *application,router *httprouter.Router){
 handler:=a.requireActivatedUser(func(w http.ResponseWriter,r *http.Request){
 var body struct{Name string}
 if r.Method=="PUT"||r.Method=="POST"{if e:=a.readJSON(w,r,&body);e!=nil{a.badRequestResponse(w,r,e);return}}
 id,_:=a.readIDParam(r)
 row,err:=(resource.Store{DB:a.models.DB}).Execute(r.Context(),a.contextGetUser(r).ID,id,r.Method,body.Name)
 if errors.Is(err,sql.ErrNoRows){a.notFoundResponse(w,r);return}
 if errors.Is(err,resource.ErrInput){a.errorResponse(w,r,422,"invalid input");return}
 a.respond(w,r,200,envelope{"record":row},err)
 })
 router.HandlerFunc("GET","/v1/NAME",a.requireActivatedUser(func(w http.ResponseWriter,r *http.Request){
 var after int64
 if value:=r.URL.Query().Get("after");value!=""{
 n,err:=strconv.ParseInt(value,10,64);if err!=nil||n<0{a.errorResponse(w,r,422,"invalid cursor");return};after=n
 }
 items,err:=(resource.Store{DB:a.models.DB}).List(r.Context(),a.contextGetUser(r).ID,after)
 a.respond(w,r,200,envelope{"records":items},err)
 }))
 router.HandlerFunc("POST","/v1/NAME",handler)
 for _,method:=range []string{"GET","PUT","DELETE"}{router.HandlerFunc(method,"/v1/NAME/:id",handler)}
})}`,
	}
	for file, src := range files {
		pathsToWrite[filepath.Join(dir, file)] = "package NAME\n" + src
	}
	for path, src := range pathsToWrite {
		b := []byte(strings.ReplaceAll(src, "NAME", name) + "\n")
		if strings.HasSuffix(path, ".go") {
			b, err = format.Source(b)
			if err != nil {
				return err
			}
		}
		f, e := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
		if e != nil {
			return e
		}
		created = append(created, path)
		_, e = f.Write(b)
		if closeErr := f.Close(); closeErr != nil {
			return closeErr
		}
		if e != nil {
			return e
		}
	}
	section := ""
	for _, method := range []string{"post", "get", "put", "delete"} {
		switch method {
		case "post":
			section += "  /v1/" + name + ":\n"
			section += "    get:\n      summary: List up to 50 owned records\n      operationId: listModule" + name + "\n      security: [{Bearer: []}]\n      parameters: [{name: after, in: query, schema: {type: integer, minimum: 0}}]\n      responses: {'200': {description: Owned records}, default: {description: Error}}\n"
		case "get":
			section += "  /v1/" + name + "/{id}:\n    parameters: [{name: id, in: path, required: true, schema: {type: integer}}]\n"
		}
		section += "    " + method + ":\n      summary: " + method + " " + name + "\n      operationId: " + method + "Module" + name + "\n      security: [{Bearer: []}]\n"
		if method == "post" || method == "put" {
			section += "      requestBody: {required: true, content: {application/json: {schema: {type: object, properties: {name: {type: string}}}}}}\n"
		}
		section += "      responses: {'200': {description: Success}, default: {description: Error}}\n"
	}
	temp, err := os.CreateTemp(filepath.Dir(spec), ".spec-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(temp.Name()) }()
	if err = temp.Chmod(0644); err == nil {
		_, err = temp.WriteString(strings.Replace(string(b), "paths:\n", "paths:\n"+section, 1))
	}
	if closeErr := temp.Close(); closeErr != nil {
		return closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(temp.Name(), spec)
}
