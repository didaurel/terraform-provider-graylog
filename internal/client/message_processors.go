// message_processors.go - Graylog's message processors configuration
//
// The order in which message processors (message filter chain, pipeline
// processor, GeoIP resolver...) run, and which are disabled
// (MessageProcessorsResource, 7.x). A GET always lists every installed
// processor, in the effective order. On PUT, Graylog silently drops
// unknown class names from the order and appends the installed processors
// the order leaves out, sorted by class name; it answers with the body it
// was sent, not the stored configuration.
package client

import (
	"context"
	"net/http"
)

const messageProcessorsConfigPath = "/system/messageprocessors/config"

// MessageProcessorDescriptor identifies a message processor.
type MessageProcessorDescriptor struct {
	Name      string `json:"name"`
	ClassName string `json:"class_name"`
}

// MessageProcessorsConfig is the processors' order and the class names of
// the disabled ones.
type MessageProcessorsConfig struct {
	ProcessorOrder     []MessageProcessorDescriptor `json:"processor_order"`
	DisabledProcessors []string                     `json:"disabled_processors"`
}

// ClassNames returns the class names of ProcessorOrder, in order.
func (c *MessageProcessorsConfig) ClassNames() []string {
	names := make([]string, len(c.ProcessorOrder))
	for i, p := range c.ProcessorOrder {
		names[i] = p.ClassName
	}
	return names
}

// GetMessageProcessorsConfig returns the current configuration, listing
// every installed processor.
// Endpoint: GET /system/messageprocessors/config
func (c *GraylogClient) GetMessageProcessorsConfig(ctx context.Context) (*MessageProcessorsConfig, error) {
	return doJSON[MessageProcessorsConfig](ctx, c, http.MethodGet, messageProcessorsConfigPath, nil)
}

// UpdateMessageProcessorsConfig stores a configuration and returns the one
// Graylog stored, read back (the PUT's answer only echoes the request).
// Endpoint: PUT /system/messageprocessors/config
func (c *GraylogClient) UpdateMessageProcessorsConfig(ctx context.Context, config *MessageProcessorsConfig) (*MessageProcessorsConfig, error) {
	body := *config
	if body.ProcessorOrder == nil {
		body.ProcessorOrder = []MessageProcessorDescriptor{}
	}
	if body.DisabledProcessors == nil {
		body.DisabledProcessors = []string{}
	}
	if err := c.doNoContent(ctx, http.MethodPut, messageProcessorsConfigPath, body, accept(http.StatusOK, http.StatusNoContent)); err != nil {
		return nil, err
	}
	return c.GetMessageProcessorsConfig(ctx)
}
