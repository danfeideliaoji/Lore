package grpc

import (
	"testing"

	pb "task-platform/api/taskplatform/v1"

	googlegrpc "google.golang.org/grpc"
)

func TestGeneratedTaskServiceContract(t *testing.T) {
	server := googlegrpc.NewServer()
	pb.RegisterTaskServiceServer(server, &pb.UnimplementedTaskServiceServer{})
	defer server.Stop()

	if got, want := pb.TaskService_ServiceDesc.ServiceName, "taskplatform.v1.TaskService"; got != want {
		t.Fatalf("service name = %q, want %q", got, want)
	}
}
