namespace go demo

struct Item {
    1: required string id
    2: required string name
}

exception BusinessError {
    1: required i32 code
    2: required string message
}

struct PingResponse {
    1: required string message
    2: required string request_id
}

service DemoService {
    PingResponse Ping() throws (1: BusinessError err)
    Item Create(1: string name) throws (1: BusinessError err)
    Item Get(1: string id) throws (1: BusinessError err)
    list<Item> List() throws (1: BusinessError err)
    Item Update(1: string id, 2: string name) throws (1: BusinessError err)
    void Delete(1: string id) throws (1: BusinessError err)
}
