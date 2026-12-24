# FunnelBarn OpenFeature provider for Go

A provider for the official [OpenFeature Go SDK](https://github.com/open-feature/go-sdk),
on top of the [FunnelBarn Go SDK](../README.md).

```bash
go get github.com/webwiebe/funnelbarn/sdks/go/openfeature
```

```go
funnelbarn.Init(funnelbarn.Options{APIKey: key, Endpoint: url, ProjectName: "my-app"})
_ = of.SetProviderAndWait(fbof.New())

client := of.NewClient("my-app")
on, _ := client.BooleanValue(ctx, "new-checkout", false,
    of.NewEvaluationContext(userID, nil))
```

See the [Go SDK README](../README.md#openfeature) for behaviour and options.
