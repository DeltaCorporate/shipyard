# shipyard validate

Check `paas.yaml` without deploying.

```bash
shipyard validate            # paas.yaml in the current folder
shipyard validate other.yaml
```

It does not contact the cluster. It lists every problem and exits with code 2 when the file is not valid, so it fits in a pipeline before the deploy.

```
paas.yaml is not valid:
   - line 7: unknown key "helth"
   - app.port: 70000 is not between 1 and 65535
   - domains: "https://shop.example.com" is not a hostname such as app.example.com, in lowercase and without https://
```

`deploy` and `rollback` make the same checks before they change anything.

## What is refused

- Unknown or repeated keys, with their line
- A missing name or image
- Ports, quantities, scaling limits, service types, variable names and hostnames that Kubernetes would refuse

## What only gives a warning

- Names that Kubernetes does not accept: `my_app` runs as `my-app`
- `build`, `addons`, `cicd.image_tag` and `cicd.namespace`: Shipyard ignores them

## Removing domains

Domains that you remove from `paas.yaml` are removed from the cluster at the next deploy. When the `domains` section goes away, those that you added with `shipyard domain add` stay. `domains: []` removes them all.

The history of deploys is on your machine. From another machine or a pipeline, Shipyard cannot know which domains `paas.yaml` had before: keep a `domains` section there, even an empty one.
