package main

import (
    "context"
    "log"
    "time"

    "google.golang.org/grpc"
    "google.golang.org/protobuf/types/known/emptypb"

    "rskk/grpc/jobpb"
)

func main() {
    conn, err := grpc.Dial("localhost:50051", grpc.WithInsecure())
    if err != nil {
        log.Fatalf("Could not connect: %v", err)
    }
    defer conn.Close()

    client := jobpb.NewJobServiceClient(conn)

    ctx, cancel := context.WithTimeout(context.Background(), time.Second*5)
    defer cancel()

    job := &jobpb.Job{
        Id:       "1",
        Title:    "Software Engineer",
        Company:  "Arisaka",
        Location: "Night City",
    }
    createResp, err := client.CreateJob(ctx, &jobpb.CreateJobRequest{Job: job})
    if err != nil {
        log.Fatalf("CreateJob error: %v", err)
    }
    log.Printf("CreateJob: %v", createResp)

    job = &jobpb.Job{
        Id:       "2",
        Title:    "Commander",
        Company:  "Militech",
        Location: "Night City",
    }
    createResp, err = client.CreateJob(ctx, &jobpb.CreateJobRequest{Job: job})
    if err != nil {
        log.Fatalf("CreateJob error: %v", err)
    }
    log.Printf("CreateJob: %v", createResp)

    getResp, err := client.GetJob(ctx, &jobpb.GetJobRequest{Id: "1"})
    if err != nil {
        log.Fatalf("GetJob error: %v", err)
    }
    log.Printf("GetJob: %v", getResp)

    listResp, err := client.ListJobs(ctx, &emptypb.Empty{})
    if err != nil {
        log.Fatalf("ListJobs error: %v", err)
    }
    log.Printf("ListJobs: %v", listResp.GetJobs())
}
