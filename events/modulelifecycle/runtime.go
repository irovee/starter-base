package modulelifecycle

import (
	"context"
	"fmt"

	"github.com/irovee/starter-base/events"
	"github.com/irovee/starter-base/httpx"
)

type ConsumerService struct {
	ServiceName string
	Consumer    events.Consumer
	Handler     events.Handler
}

func (service ConsumerService) Name() string { return service.ServiceName }
func (service ConsumerService) Run(ctx context.Context) error {
	if service.Consumer == nil || service.Handler == nil {
		return fmt.Errorf("event consumer and handler are required")
	}
	err := service.Consumer.Start(ctx, service.Handler)
	if ctx.Err() != nil {
		return nil
	}
	return err
}

// BackgroundServices projects validated consumer ownership into the canonical
// Base runtime lifecycle. Disabled groups intentionally register no goroutine.
func BackgroundServices(composition *events.ConsumerComposition) ([]httpx.BackgroundService, error) {
	if composition == nil {
		return nil, fmt.Errorf("consumer composition is required")
	}
	var services []httpx.BackgroundService
	for _, spec := range composition.Specs() {
		if !spec.Enabled {
			continue
		}
		router, err := events.NewRouter(spec.Routes...)
		if err != nil {
			return nil, err
		}
		services = append(services,
			ConsumerService{ServiceName: spec.ConsumerGroup, Consumer: spec.Consumer, Handler: router},
			ConsumerService{ServiceName: spec.ConsumerGroup + "-dead-letter", Consumer: spec.DeadLetter, Handler: spec.TerminalHandler},
		)
	}
	return services, nil
}
