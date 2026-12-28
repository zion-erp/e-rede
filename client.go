package erede

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sync"

	"github.com/hashicorp/go-hclog"
)

var (
	lock = sync.Mutex{}
)

var defaultHTTPClient = &http.Client{}

type ERedeClient struct {
	headers map[string]string
	Config  Config
	log     hclog.Logger
	ctx     context.Context
	// HTTPClient sends the calls; nil means a plain client with no timeout.
	HTTPClient *http.Client
}

func NewClient(config Config, log hclog.Logger) *ERedeClient {
	c := &ERedeClient{
		Config: config,
		log:    log,
	}
	return c
}

// SetContext binds the client to the request it serves: its calls carry the context's values, so
// a tracing HTTPClient can log them under its trace id. They never carry its cancellation: a call already
// sent to the acquirer is not abandoned because the caller went away.
func (c *ERedeClient) SetContext(ctx context.Context) {
	c.ctx = ctx
}

func (c *ERedeClient) requestContext() context.Context {
	if c.ctx == nil {
		return context.Background()
	}
	return context.WithoutCancel(c.ctx)
}

func (c *ERedeClient) httpClient() *http.Client {
	if c.HTTPClient != nil {
		return c.HTTPClient
	}
	return defaultHTTPClient
}

func (c *ERedeClient) Delete(url string) *Response {
	return c.Send(http.MethodDelete, url, nil)
}

func (c *ERedeClient) Get(url string) *Response {
	return c.Send(http.MethodGet, url, nil)
}

func (c *ERedeClient) Post(url string, data any) *Response {
	return c.Send(http.MethodPost, url, data)
}

func (c *ERedeClient) Put(url string, data any) *Response {
	return c.Send(http.MethodPut, url, data)
}

func (c *ERedeClient) basicAuth(username, password string) string {
	auth := username + ":" + password
	return base64.StdEncoding.EncodeToString([]byte(auth))
}

func (c *ERedeClient) initNewRequest(hasBody bool) {
	c.headers = make(map[string]string)
	c.AddHeader("User-Agent", fmt.Sprintf("ERede/%s Golang SDK", c.Config.Version))
	c.AddHeader("Authorization", fmt.Sprintf("Basic %s", c.basicAuth(c.Config.Filiation, c.Config.Token)))
	if hasBody {
		c.AddHeader("Content-Type", "application/json")
	} else {
		c.AddHeader("Content-Length", "0")
	}
	c.AddHeader("Transaction-Response", "brand-return-opened")
}

func (c *ERedeClient) Send(method, url string, data any) *Response {
	var body io.Reader

	hasBody := data != nil
	if hasBody {
		dt, err := json.Marshal(data)
		if err != nil {
			return &Response{
				Error: errInRequestBody(url, dt),
			}
		}
		body = bytes.NewReader(dt)
		c.log.Debug(fmt.Sprintf("%s [url] = %s [body] = %s \r\n", method, url, string(dt[:])))
	} else {
		c.log.Debug(fmt.Sprintf("%s [url] = %s \r\n", method, url))
	}

	c.initNewRequest(hasBody)

	req, err := http.NewRequestWithContext(c.requestContext(), method, url, body)
	if err != nil {
		return &Response{Error: err}
	}
	c.setHeaders(req)

	res, err := c.httpClient().Do(req)
	if err != nil {
		// No response arrived (transport failure or timeout): Code stays 0.
		c.log.Debug(fmt.Sprintf("error do: %s", err.Error()))
		return &Response{
			Error: err,
		}
	}
	defer res.Body.Close()

	content, err := io.ReadAll(res.Body)
	if err != nil {
		c.log.Debug(fmt.Sprintf("error readAll: %s\r\nbody: %s", err.Error(), string(content[:])))
		return &Response{
			Error: err,
			Code:  res.StatusCode,
		}
	}

	c.log.Debug(fmt.Sprintf("response: %d: %s", res.StatusCode, string(content[:])))

	response := &Response{
		Code:    res.StatusCode,
		Payload: content,
	}

	if res.StatusCode >= http.StatusBadRequest {
		err = json.Unmarshal(content, &response.ApiErrors)
		if err != nil {
			er := &ApiError{}
			err = json.Unmarshal(content, &er)
			if err == nil {
				response.ApiErrors = append(response.ApiErrors, er)
			}
		}
		response.Error = errors.New(string(content[:]))
	}

	return response
}

func (c *ERedeClient) AddHeader(key, value string) {
	lock.Lock()
	defer lock.Unlock()
	if c.headers == nil {
		c.headers = make(map[string]string)
	}
	c.headers[key] = value
}

func (c *ERedeClient) Header(key string) string {
	return c.headers[key]
}

func (c *ERedeClient) setHeaders(req *http.Request) {
	lock.Lock()
	defer lock.Unlock()
	for k, v := range c.headers {
		req.Header.Add(k, v)
	}
	req.Header.Add("Accept", "application/json")
}

func ByteArrayToStruct[T any](b []byte) (*T, error) {
	r := new(T)
	if len(b) > 0 {
		err := json.Unmarshal(b, r)
		if err != nil {
			return nil, err
		}
	}
	return r, nil
}

func UpdateStructWithByteArray[T any](b []byte, c *T) error {
	if len(b) > 0 {
		err := json.Unmarshal(b, c)
		if err != nil {
			return err
		}
	}
	return nil
}

func errInRequestBody(method string, obj any) error {
	return fmt.Errorf("error in marshal request body method [%s]\r\nbody: %v", method, obj)
}
