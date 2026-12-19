package main

import (
    "context"
    "fmt"
    "log"
    "net"
    "sync"

    "google.golang.org/grpc"
    "google.golang.org/protobuf/types/known/emptypb"

    "rskk/grpc/jobpb"
)

type jobServer struct {
    jobpb.UnimplementedJobServiceServer
    jobs map[string]*jobpb.Job
    mu   sync.Mutex
}

func (s *jobServer) CreateJob(ctx context.Context, req *jobpb.CreateJobRequest) (*jobpb.Job, error) {
    s.mu.Lock()
    defer s.mu.Unlock()

    job := req.GetJob()
    if _, exists := s.jobs[job.GetId()]; exists {
        return nil, fmt.Errorf("job with id %s already exists", job.GetId())
    }

    s.jobs[job.GetId()] = job
    return job, nil
}

func (s *jobServer) GetJob(ctx context.Context, req *jobpb.GetJobRequest) (*jobpb.Job, error) {
    s.mu.Lock()
    defer s.mu.Unlock()

    job, exists := s.jobs[req.GetId()]
    if !exists {
        return nil, fmt.Errorf("job with id %s not found", req.GetId())
    }

    return job, nil
}

func (s *jobServer) ListJobs(ctx context.Context, _ *emptypb.Empty) (*jobpb.JobListResponse, error) {
    s.mu.Lock()
    defer s.mu.Unlock()

    jobs := make([]*jobpb.Job, 0, len(s.jobs))
    for _, job := range s.jobs {
        jobs = append(jobs, job)
    }

    return &jobpb.JobListResponse{Jobs: jobs}, nil
}

func main() {
    server := grpc.NewServer()
    jobService := &jobServer{
        jobs: make(map[string]*jobpb.Job),
    }

    jobpb.RegisterJobServiceServer(server, jobService)

    listener, err := net.Listen("tcp", ":50051")
    if err != nil {
        log.Fatalf("Can't listen on port50051: %v", err)
    }

    log.Println("Server is running on port 50051...")
    if err := server.Serve(listener); err != nil {
        log.Fatalf("Serve failed: %v", err)
    }
}
