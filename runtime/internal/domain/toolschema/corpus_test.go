// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package toolschema_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/domain/toolschema"
)

// corpus holds realistic MCP tool schemas with typical arguments. They are hand-written after the shapes common
// servers publish (filesystem, GitHub, Slack, web search, hotel search and booking APIs, zod-to-json-schema output in
// draft-07, OpenAPI-derived schemas with nullable, formats and components); none is copied from a server. Every
// schema must pass Check and every argument set CheckArguments: the checks must not refuse ordinary tools.
var corpus = []struct {
	name, schema string
	args         []string
}{
	{
		"filesystem read_file (zod, draft-07)",
		`{"$schema":"http://json-schema.org/draft-07/schema#","type":"object","additionalProperties":false,
		  "properties":{"path":{"type":"string"},"head":{"type":"number","description":"first N lines"},"tail":{"type":"number"}},
		  "required":["path"]}`,
		[]string{`{"path":"/srv/data/notes.txt"}`, `{"path":"/srv/a.log","tail":20}`},
	},
	{
		"filesystem edit_file (zod, draft-07)",
		`{"$schema":"http://json-schema.org/draft-07/schema#","type":"object","additionalProperties":false,
		  "properties":{"path":{"type":"string"},
		   "edits":{"type":"array","items":{"type":"object","additionalProperties":false,
		     "properties":{"oldText":{"type":"string","description":"Text to search for"},"newText":{"type":"string"}},
		     "required":["oldText","newText"]}},
		   "dryRun":{"type":"boolean","default":false}},
		  "required":["path","edits"]}`,
		[]string{`{"path":"/srv/a.go","edits":[{"oldText":"foo","newText":"bar"},{"oldText":"x := 1","newText":"x := 2"}],"dryRun":true}`},
	},
	{
		"GitHub create_issue",
		`{"$schema":"http://json-schema.org/draft-07/schema#","type":"object","additionalProperties":false,
		  "properties":{"owner":{"type":"string","pattern":"^[A-Za-z0-9-]{1,39}$"},"repo":{"type":"string","pattern":"^[A-Za-z0-9._-]{1,100}$"},
		   "title":{"type":"string","minLength":1,"maxLength":256},"body":{"type":"string"},
		   "assignees":{"type":"array","items":{"type":"string"},"maxItems":10},
		   "labels":{"type":"array","items":{"type":"string"},"uniqueItems":true},
		   "milestone":{"anyOf":[{"type":"number"},{"type":"null"}]}},
		  "required":["owner","repo","title"]}`,
		[]string{`{"owner":"octo-org","repo":"hello.world","title":"Crash on start","body":"Steps:\n1. run\n2. see","labels":["bug","p1"],"milestone":null}`},
	},
	{
		"GitHub push_files",
		`{"type":"object","properties":{"owner":{"type":"string"},"repo":{"type":"string"},"branch":{"type":"string"},
		   "files":{"type":"array","minItems":1,"items":{"$ref":"#/$defs/file"}},"message":{"type":"string"}},
		  "required":["owner","repo","branch","files","message"],
		  "$defs":{"file":{"type":"object","properties":{"path":{"type":"string"},"content":{"type":"string"}},"required":["path","content"],"additionalProperties":false}}}`,
		[]string{`{"owner":"o","repo":"r","branch":"main","message":"add","files":[{"path":"a.md","content":"# A"},{"path":"b/c.txt","content":"c"}]}`},
	},
	{
		"Slack post_message",
		`{"type":"object","properties":{"channel_id":{"type":"string","pattern":"^[CDG][A-Z0-9]{8,}$"},"text":{"type":"string","maxLength":40000},
		   "thread_ts":{"type":"string","pattern":"^\\d+\\.\\d+$"},"unfurl_links":{"type":"boolean"}},
		  "required":["channel_id","text"]}`,
		[]string{`{"channel_id":"C024BE91L","text":"Deploy finished :rocket:","thread_ts":"1712345678.000200"}`},
	},
	{
		"web search",
		`{"type":"object","properties":{"query":{"type":"string","minLength":1,"maxLength":400},
		   "count":{"type":"integer","minimum":1,"maximum":20,"default":10},
		   "freshness":{"type":"string","enum":["pd","pw","pm","py"]},"country":{"type":"string","pattern":"^[A-Z]{2}$"},
		   "safesearch":{"type":"string","enum":["off","moderate","strict"]}},
		  "required":["query"],"additionalProperties":false}`,
		[]string{`{"query":"vegan restaurants near Piazza Navona","count":5,"freshness":"pm","country":"IT"}`},
	},
	{
		"hotel search (OpenAPI-derived)",
		`{"type":"object","additionalProperties":false,
		  "properties":{
		   "cityCode":{"type":"string","pattern":"^[A-Z]{3}$","example":"ROM"},
		   "checkInDate":{"type":"string","format":"date"},"checkOutDate":{"type":"string","format":"date"},
		   "adults":{"type":"integer","format":"int32","minimum":1,"maximum":9},
		   "roomQuantity":{"type":"integer","format":"int32","nullable":true},
		   "priceRange":{"type":"string","pattern":"^\\d*-\\d*$","nullable":true},
		   "currency":{"type":"string","pattern":"^[A-Z]{3}$"},
		   "amenities":{"type":"array","items":{"type":"string","enum":["SWIMMING_POOL","SPA","FITNESS_CENTER","WIFI","PARKING","PETS_ALLOWED","AIR_CONDITIONING"]}},
		   "ratings":{"type":"array","maxItems":4,"items":{"type":"string","enum":["1","2","3","4","5"]}},
		   "location":{"$ref":"#/$defs/GeoCode","nullable":true}},
		  "required":["cityCode","checkInDate","checkOutDate"],
		  "$defs":{"GeoCode":{"type":"object","properties":{"latitude":{"type":"number","format":"double","minimum":-90,"maximum":90},"longitude":{"type":"number","format":"double","minimum":-180,"maximum":180}},"required":["latitude","longitude"]}},
		  "x-amadeus":{"version":"3"}}`,
		[]string{
			`{"cityCode":"ROM","checkInDate":"2027-03-01","checkOutDate":"2027-03-04","adults":2,"roomQuantity":null,"amenities":["WIFI","SPA"],"ratings":["4","5"],"location":{"latitude":41.8986,"longitude":12.4769}}`,
			`{"cityCode":"BER","checkInDate":"2027-05-10","checkOutDate":"2027-05-11","priceRange":"100-250","currency":"EUR","location":null}`,
		},
	},
	{
		"booking create (OpenAPI-derived)",
		`{"type":"object","properties":{
		   "offerId":{"type":"string","format":"uuid"},
		   "guests":{"type":"array","minItems":1,"maxItems":9,"items":{"$ref":"#/$defs/Guest"}},
		   "payment":{"$ref":"#/$defs/Payment"},
		   "remarks":{"type":"string","maxLength":500,"nullable":true}},
		  "required":["offerId","guests","payment"],
		  "$defs":{
		   "Guest":{"type":"object","properties":{"title":{"type":"string","enum":["MR","MS","MRS","DR"]},"firstName":{"type":"string","minLength":1},"lastName":{"type":"string","minLength":1},
		     "email":{"type":"string","format":"email"},"phone":{"type":"string","pattern":"^\\+[1-9][0-9]{6,14}$"},"birthDate":{"type":"string","format":"date","nullable":true}},
		     "required":["firstName","lastName"],"additionalProperties":false},
		   "Payment":{"type":"object","properties":{"method":{"type":"string","enum":["CREDIT_CARD","VOUCHER"]},"amount":{"type":"string","pattern":"^\\d+(\\.\\d{1,2})?$"},"currency":{"type":"string","pattern":"^[A-Z]{3}$"},"reference":{"type":"string","format":"password"}},"required":["method"]}}}`,
		[]string{`{"offerId":"0b0a9b8e-2f43-4c0e-9d5b-6f8a5d2c1e11","guests":[{"title":"MS","firstName":"Ada","lastName":"Lovelace","email":"ada@example.com","phone":"+441234567890"},{"firstName":"Charles","lastName":"Babbage","birthDate":null}],"payment":{"method":"VOUCHER","amount":"412.50","currency":"EUR","reference":"r"},"remarks":null}`},
	},
	{
		"restaurant reservation (zod union, draft-07)",
		`{"$schema":"http://json-schema.org/draft-07/schema#","type":"object","additionalProperties":false,
		  "properties":{"restaurantId":{"type":"string"},"partySize":{"type":"integer","exclusiveMinimum":0,"maximum":20},
		   "when":{"anyOf":[{"type":"string","format":"date-time"},{"type":"object","properties":{"date":{"type":"string","format":"date"},"slot":{"type":"string","enum":["lunch","dinner"]}},"required":["date","slot"],"additionalProperties":false}]},
		   "notes":{"anyOf":[{"type":"string","maxLength":200},{"type":"null"}]},
		   "contact":{"$ref":"#/definitions/contact","description":"who to call"}},
		  "definitions":{"contact":{"type":"object","properties":{"name":{"type":"string"},"phone":{"type":"string"}},"required":["name"],"additionalProperties":false}},
		  "required":["restaurantId","partySize","when"]}`,
		[]string{
			`{"restaurantId":"r-77","partySize":4,"when":"2027-03-02T19:30:00+01:00","notes":null}`,
			`{"restaurantId":"r-78","partySize":2,"when":{"date":"2027-03-03","slot":"lunch"},"contact":{"name":"Ada"}}`,
		},
	},
	{
		"calendar list_events (2019-09)",
		`{"$schema":"https://json-schema.org/draft/2019-09/schema","type":"object","properties":{
		   "calendarId":{"type":"string"},"timeMin":{"type":"string","format":"date-time"},"timeMax":{"type":"string","format":"date-time"},
		   "maxResults":{"type":"integer","minimum":1,"maximum":2500},"orderBy":{"enum":["startTime","updated"]}},
		  "dependentRequired":{"orderBy":["timeMin"]},"required":["calendarId"]}`,
		[]string{`{"calendarId":"primary","timeMin":"2027-01-01T00:00:00Z","maxResults":50,"orderBy":"startTime"}`},
	},
	{
		"pet store (OpenAPI components, unknown keywords)",
		`{"type":"object","properties":{"pet":{"$ref":"#/components/schemas/Pet"},"photo":{"type":"string","contentEncoding":"base64","contentMediaType":"image/png"}},
		  "required":["pet"],
		  "components":{"schemas":{"Pet":{"type":"object","properties":{"id":{"type":"integer","format":"int64"},"name":{"type":"string","example":"Rex"},
		    "category":{"$ref":"#/components/schemas/Category"},"status":{"type":"string","enum":["available","sold"],"x-enum-varnames":["A","S"]}},
		    "discriminator":{"propertyName":"petType"},"xml":{"name":"Pet"}},
		   "Category":{"type":"object","properties":{"id":{"type":"integer","format":"int64"},"name":{"type":"string"}}}}}}`,
		[]string{`{"pet":{"id":10,"name":"Rex","category":{"id":1,"name":"dog"},"status":"available"}}`},
	},
}

// batch is a large batch call: up to 500 records of a CRM upsert, each with a few typed fields.
const batch = `{"type":"object","additionalProperties":false,"required":["records"],
 "properties":{"object":{"type":"string","enum":["contact","company","deal"]},
  "records":{"type":"array","minItems":1,"maxItems":500,"items":{"$ref":"#/$defs/record"}}},
 "$defs":{"record":{"type":"object","additionalProperties":false,"required":["externalId","email"],"properties":{
  "externalId":{"type":"string","pattern":"^[a-z0-9-]{1,64}$"},"email":{"type":"string","format":"email"},
  "name":{"type":"string","maxLength":200},"score":{"type":"integer","minimum":0,"maximum":100},
  "stage":{"type":"string","enum":["lead","qualified","customer","churned"]},"tags":{"type":"array","items":{"type":"string"},"maxItems":10}}}}}`

func batchArgs(n int) string {
	var b strings.Builder
	b.WriteString(`{"object":"contact","records":[`)
	for i := range n {
		if i > 0 {
			b.WriteString(",")
		}
		fmt.Fprintf(&b, `{"externalId":"c-%d","email":"user%d@example.com","name":"User %d","score":%d,"stage":"lead","tags":["import"]}`, i, i, i, i%101)
	}
	b.WriteString(`]}`)
	return b.String()
}

func TestRealisticToolSchemasAndArgumentsPass(t *testing.T) {
	for _, c := range append(corpus, struct {
		name, schema string
		args         []string
	}{"large batch call", batch, []string{batchArgs(400)}}) {
		t.Run(c.name, func(t *testing.T) {
			if err := toolschema.Check([]byte(c.schema)); err != nil {
				t.Fatalf("refused: %v", err)
			}
			for _, a := range c.args {
				if err := toolschema.CheckArguments([]byte(a)); err != nil {
					t.Errorf("arguments of %d bytes: %v", len(a), err)
				}
			}
		})
	}
}
