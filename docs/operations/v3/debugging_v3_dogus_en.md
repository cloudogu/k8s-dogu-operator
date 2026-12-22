# Debugging V3 Dogus

If a dogu does not run properly, it might need to be debugged inside the cluster by connecting to it's pod(s) via `kubectl`. In many cases the procedures are the same between V2 and V3 dogus, but there are some differences. 
While V2 dogus had a [`supportMode`](../dogu_support_mode_en.md) flag in their Dogu-CR, this is no longer the case for V3 dogus. But you can achieve very similar results by making use of the [`kubectl debug`](https://kubernetes.io/docs/reference/kubectl/generated/kubectl_debug/) command.

## Attaching to a Running Pod

In the simplest of cases, you can just open a shell on the Dogu's pod you are interested in:

```bash
kubectl exec -it <pod-name> -- /bin/sh
```
This only works if the pod is able to start up and keep running, and if it contains a tool like `sh` you can utilize. Distroless containers do not provide you with any tooling you might use for debugging.

If it is not the main container of the pod you are interested in, you can use the `--container` option to connect to a sidecar or a hanging init container instead: 

```bash
kubectl exec -it <pod-name> --container <container-name> -- /bin/sh
```

In case of distroless containers this won't get you any further, so you might want to consider adding a debug container to the pod instead.

## Adding an Ephemeral Container to a Pod

You can also add a debug container with an image of your choice to an existing pod by using the `kubectl debug` command:

```bash
kubectl debug <pod-name> -it --image=alpine --target=<container-name> --profile=general
```
This provides you with a shell, where you can examine the target container's running processes using the likes of `ps` or `top`, and have access to the filesystem of the target container via `/proc/<pid>/root/` (where `<pid>` is the process id of the target container's root process, typically just `1`).

If your container is running as non-root, you might need to use an image running as the same user, or use a custom security profile with the `--custom` option.


## Examining a Copy of a Pod
In case of startup failures, the pod might hang in a restart loop, which is what the old `supportMode` was there to solve. To get a similar effect you can create a (modified) copy of the pod to examine it, using the `--copy-to` option of `kubectl debug`, and replace the startup command by anything else. 

You can e.g. start a copy of the nexus pod replacing the start of the nexus application by running a shell, so you can directly examine the filesystem inside the pod copy:

```bash
kubectl debug <nexus-pod-name> --copy-to nexus-debug  -it --container=nexus --keep-labels --same-node --profile=general -- sh 
```
> [!Tip]
> The `--keep-labels` option also copies the labels of the original pod, which in case of Nexus are needed for the pod being able to communicate with the database. As Nexus' init container attempts to connect to the database, the main nexus container never gets started if the database is not reachable.
> 
> The `--same-node` option is necessary, if the pod mounts any PVC in ReadWriteOnce (RWO) mode, to ensure that the pod copy can mount the same PVC, which is only possible if the pod copy is scheduled on the same node as the original pod.

## Cleanup

Don't forget to manually clean up any pods created via `kubectl debug --copy-to`, after you are done with debugging. Ephemeral containers added to a pod cannot be directly deleted, but they will disappear after the pod is restarted.


## Permissions
For all this you need to have the necessary permissions to create, update/patch and delete (for cleanup) pods and/or ephemeral containers. So, depending on what you intend to do, you need not only modifying permissions on `pods`, but also on the subresources `pods/exec` resp. `pods/ephemeralcontainers`.

>[!Warning]
> Keep in mind that the required permissions also provide the ability to get access to any data on the pods, including any mounted secrets.

## References
- [supportMode for V2 dogus](../dogu_support_mode_en.md)
- [kubectl exec](https://kubernetes.io/docs/reference/kubectl/generated/kubectl_exec/)
- [kubectl debug](https://kubernetes.io/docs/reference/kubectl/generated/kubectl_debug/)
- [Debug Running Pods](https://kubernetes.io/docs/tasks/debug/debug-application/debug-running-pod/)