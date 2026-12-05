package main

import (
	"slices"
	"testing"
)

const contract = `openapi: 3.1.0
paths:
  /a/{item_id}:
    post:
      parameters:
        - {name: item_id, in: path}
        - {name: pageSize, in: query}
        - {name: Gear-Timeout, in: header}
        - {$ref: '#/components/parameters/Shared'}
      requestBody:
        content:
          application/json:
            schema:
              type: object
              properties:
                good_name: {type: string}
                badName:
                  type: object
                  properties:
                    inner_ok: {type: string}
                    Inner: {type: string}
                  example: {notChecked: 1}
                properties: {type: string}
components:
  parameters:
    Shared: {name: sharedThing, in: query}
  schemas:
    X:
      x-extensible-enum: [someValue]
      properties:
        a/b: {type: string}
        v2_value: {type: string}
`

func TestContractNames(t *testing.T) {
	got, err := contractNames([]byte(contract))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		`contract/openapi.yaml:7: /paths/~1a~1{item_id}/post/parameters/1/name: parameter "pageSize" is not snake_case`,
		`contract/openapi.yaml:17: /paths/~1a~1{item_id}/post/requestBody/content/application~1json/schema/properties/badName: property "badName" is not snake_case`,
		`contract/openapi.yaml:21: /paths/~1a~1{item_id}/post/requestBody/content/application~1json/schema/properties/badName/properties/Inner: property "Inner" is not snake_case`,
		`contract/openapi.yaml:26: /components/parameters/Shared/name: parameter "sharedThing" is not snake_case`,
		`contract/openapi.yaml:31: /components/schemas/X/properties/a~1b: property "a/b" is not snake_case`,
	}
	if !slices.Equal(got, want) {
		t.Errorf("got\n%v\nwant\n%v", got, want)
	}
}
